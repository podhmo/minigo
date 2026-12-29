package hostbridge

import (
	"fmt"
	"reflect"
	"slices"
	"sync"

	"github.com/podhmo/minigo/internal/runtime"
)

// callScopeStack is the per-goroutine stack of script containers the
// calls running on that goroutine projected to host values. A map or
// slice crossing an `any` parameter becomes a real host map/slice —
// reflect ops like template's {{range}} keep working — while this
// registry lets a callback arg arriving as that projection resolve
// back to the script value, keeping its typedef and method set (a
// FuncMap func's `interface{ Encode() string }` param). Entries are
// pushed per host call and dropped when it returns, so a freed host
// map's address can never resolve to a stale script value.
//
// Each entry also snapshots both sides at the last merge, so pull
// (host->script before a callback) and sync (script->host after it)
// apply only the side that moved: a closure writing the script map
// between callbacks survives the next pull, a host write to the
// projection survives the next sync.
type sliceReg struct {
	base     uintptr
	elemSize uintptr
	n        int
	v        *runtime.Slice
}

// projEntry is one projection's merge state: the script value, the
// host value it crossed as, the script key set/value snapshot and the
// host key set at the last merge. The snapshots tell a script-side
// write (key added, value changed, key deleted) from a host-side one —
// without them every pull or sync would clobber the other side.
type projEntry struct {
	sv    runtime.Value
	rv    reflect.Value
	epoch uint64
	snap  map[string]runtime.Value // script key repr -> value at last merge
	elems []runtime.Value          // a script slice's elements at last merge
	host  map[string]bool          // host key repr -> seen at last merge
}

type callScopeStack struct {
	mu sync.Mutex
	// walk folds repeat projections of the same script object inside one
	// merge pass, so write-back reprojection reuses the projection the host
	// already holds instead of minting a fresh one. Ordinary nested host
	// calls use fresh walks: a script mutation made immediately before the
	// inner call must marshal as its current value, not a cached copy.
	walk *runtime.Walk
	// scopes maps a projected host container's pointer to its merge
	// state; slices mirrors the slice registrations so a windowed
	// sub-slice projection resolves by range; used tracks the
	// projections a callback actually consumed so write-back leaves
	// their script value authoritative.
	scopes []map[uintptr]*projEntry
	// scriptScopes mirrors scopes with the reverse lookup: merging a parent
	// container often needs the child projection by script identity, and a
	// row list would make a scan over every entry quadratic.
	scriptScopes []map[runtime.Value]*projEntry
	// walks mirrors scopes: one conversion-identity walk per host call, so
	// two args in the same call share a projection without leaking that
	// copy into a nested or later host call.
	walks []*runtime.Walk
	// callers mirrors scopes: who made each host call.
	callers []runtime.VMCaller
	// names mirrors scopes: the members a template run's templates spell,
	// nil for any other call. next is the set the coming scope takes.
	names  []*memberNames
	next   *memberNames
	slices []sliceReg
	used   map[uintptr]bool
	active map[structProjectionKey]activeProjection
	// scriptEpoch advances whenever invoked script code returns: it may
	// have mutated any captured object. Each conversion walk records the
	// epoch a struct projection last represented, so conversion identity
	// can refresh exactly once after a mutation barrier instead of either
	// serving the stale copy or re-running methods on every repeated edge.
	scriptEpoch uint64
	// originals strongly owns the script values backing struct projections
	// for the duration of this goroutine's outermost host call. The
	// process-wide StructOrig registry is weak; this bounded lifetime is
	// what makes a projection handed back during its owning call round-trip.
	originals map[runtime.Value]bool
	// merging is nonzero while a sync/pull merge pass iterates the
	// scopes. Re-projections a merge drives must not feed back into
	// the merge machinery: a projection registered mid-merge only
	// inflates every later pass, and an eager method call's own host
	// calls re-enter pull/sync — together compounding without bound
	// (issue #1399). While merging, registerProjected skips new
	// entries, nested pullUsedEntries/syncRegistered calls no-op, and
	// struct projections bind callable members lazily.
	merging int
}

// callScopes maps goroutine id -> its stack of projection scopes. The
// goroutine that runs a host call is the only one that registers and
// resolves projections for it; a foreign goroutine (a parked call's
// helper, a template calling from another proc) simply misses the
// lookup and falls back to the plain unbox.
var callScopes sync.Map // int64 -> *callScopeStack

func (m *Marshal) callGid() int64 {
	if m.GoroutineID == nil {
		return 0
	}
	return m.GoroutineID()
}

// scopedWalk starts a marshal over the current conversion-identity walk.
// Ordinary host calls use the walk of their own scope: arguments in one
// call share projections, while nested and later calls cannot reuse a
// stale completed copy. Merge passes use their pass-wide walk instead.
// In-progress struct projections are seeded into either walk so a method
// that re-enters template rendering with its own receiver sees the object
// already being built rather than recursively reprojecting it.
func (m *Marshal) scopedWalk() *HostMarshal {
	st, ok := m.ownStack()
	if !ok {
		return m.NewWalk()
	}
	s := st
	s.mu.Lock()
	var names *memberNames
	if n := len(s.names); n > 0 {
		names = s.names[n-1]
	}
	var w *runtime.Walk
	if names != nil {
		// A template run converts every object once: what a method returned
		// stands until the template ends, and a merge after a callback
		// refreshes the fields of the objects it meets.
		w = s.walks[len(s.walks)-1]
	} else if s.merging > 0 {
		if s.walk == nil {
			s.walk = runtime.NewWalk()
		}
		w = s.walk
	} else if n := len(s.walks); n > 0 {
		w = s.walks[n-1]
	}
	for key, ap := range s.active {
		if key.names != names.id() {
			// a method that renders another template with its own receiver
			// needs the members that template names
			continue
		}
		w.Register(key, ap.out)
		w.Register(ap.recv, ap.out)
	}
	s.mu.Unlock()
	if w == nil {
		return m.NewWalk()
	}
	return m.newMarshal(w, names)
}

// PushCallScope opens a projection scope for the duration of a host
// call that vc makes; the returned func closes it. Nested calls on one goroutine
// nest scopes so an inner call's close keeps the outer projections.
func (m *Marshal) PushCallScope(vc runtime.VMCaller) func() {
	gid := m.callGid()
	if gid == 0 {
		return func() {}
	}
	st, _ := callScopes.LoadOrStore(gid, &callScopeStack{})
	s := st.(*callScopeStack)
	s.mu.Lock()
	s.scopes = append(s.scopes, map[uintptr]*projEntry{})
	s.scriptScopes = append(s.scriptScopes, map[runtime.Value]*projEntry{})
	s.walks = append(s.walks, runtime.NewWalk())
	s.callers = append(s.callers, vc)
	s.names = append(s.names, s.next)
	s.next = nil
	if s.used == nil {
		s.used = map[uintptr]bool{}
	}
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		s.scopes = s.scopes[:len(s.scopes)-1]
		s.scriptScopes = s.scriptScopes[:len(s.scriptScopes)-1]
		s.walks = s.walks[:len(s.walks)-1]
		s.callers[len(s.callers)-1] = nil
		s.callers = s.callers[:len(s.callers)-1]
		s.names = s.names[:len(s.names)-1]
		n := len(s.scopes)
		s.mu.Unlock()
		if n == 0 {
			callScopes.CompareAndDelete(gid, st)
		}
	}
}

// liveCaller is the caller for a script function that the host kept with vc.
// A package variable outlives the process that initialized it: what
// `sync.Pool{New: f}` holds runs in the process whose host call reached it
// when the first one has ended.
func (m *Marshal) liveCaller(vc runtime.VMCaller) runtime.VMCaller {
	if live := m.successor(vc); live != nil {
		return live
	}
	return vc
}

// liveMember is liveCaller for a script value that the host kept.
func (m *Marshal) liveMember(vc runtime.MemberCaller) runtime.MemberCaller {
	if live := m.successor(vc); live != nil {
		return live
	}
	return vc
}

// successor is the caller of the innermost host call of this goroutine when
// the process of vc has ended, and nil otherwise.
func (m *Marshal) successor(vc any) runtime.VMCaller {
	if p, ok := vc.(runtime.ProcessCaller); !ok || !p.ProcessEnded() {
		return nil
	}
	s, ok := m.ownStack()
	if !ok {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if n := len(s.callers); n > 0 {
		return s.callers[n-1]
	}
	return nil
}

// ownStack returns the calling goroutine's projection stack; a foreign
// goroutine (a parked call's helper, a template on another proc) has
// none and misses the lookup.
func (m *Marshal) ownStack() (*callScopeStack, bool) {
	gid := m.callGid()
	if gid == 0 {
		return nil, false
	}
	v, ok := callScopes.Load(gid)
	if !ok {
		return nil, false
	}
	return v.(*callScopeStack), true
}

// stackFlag evaluates f under the caller's stack lock — false when the
// goroutine owns no call-scope stack.
func (m *Marshal) stackFlag(f func(*callScopeStack) bool) bool {
	st, ok := m.ownStack()
	if !ok {
		return false
	}
	s := st
	s.mu.Lock()
	defer s.mu.Unlock()
	return f(s)
}

// insideMerge reports whether the calling goroutine is running a
// sync/pull merge pass — projections a merge builds ride on it (issue
// #1399): re-projecting eagerly calls the same members the outer
// projection did, and each eager call's own host calls re-enter the
// merge. Callable members bind lazily instead.
func (m *Marshal) insideMerge() bool {
	return m.stackFlag(func(s *callScopeStack) bool { return s.merging > 0 })
}

// registerProjected records v for the duration of the running host
// call: v is a script map or slice that crossed an `any` parameter as
// the plain host container out — the projection keeps no method set,
// so a callback receiving out back (a FuncMap arg) resolves to v,
// which still carries the typedef's methods. Anonymous containers
// register too: the shared-identity model applies to every map/slice.
func (m *Marshal) registerProjected(v runtime.Value, out any) {
	switch v.(type) {
	case *runtime.Map, *runtime.Slice:
	default:
		return
	}
	rv := reflect.ValueOf(out)
	for rv.IsValid() && rv.Kind() == reflect.Interface {
		rv = rv.Elem()
	}
	if !rv.IsValid() || (rv.Kind() != reflect.Map && rv.Kind() != reflect.Slice) || rv.IsNil() {
		return
	}
	var reg *sliceReg
	if ss, ok := v.(*runtime.Slice); ok && rv.Kind() == reflect.Slice {
		reg = &sliceReg{base: rv.Pointer(), elemSize: rv.Type().Elem().Size(), n: int(ss.Len()), v: ss}
	}
	if rv.Pointer() == 0 {
		return
	}
	st, ok := m.ownStack()
	if !ok {
		return
	}
	e := &projEntry{sv: v, rv: rv}
	if sm, ok := v.(*runtime.Map); ok {
		e.snap = scriptSnap(sm)
		e.host = hostSnap(rv)
	}
	if ss, ok := v.(*runtime.Slice); ok {
		e.elems = elemSnap(ss)
	}
	s := st
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.epoch = s.scriptEpoch; s.merging > 0 {
		// a merge re-projects containers to fresh host values; tracking
		// each fresh projection would grow the merge set every pass —
		// the next callback would then merge an ever-larger list
		// (issue #1399).
		return
	}
	if n := len(s.scopes); n > 0 {
		s.scopes[n-1][rv.Pointer()] = e
		s.scriptScopes[n-1][v] = e
		if u := runtime.Unwrap(v); u != v {
			s.scriptScopes[n-1][u] = e
		}
		if reg != nil {
			s.slices = append(s.slices, *reg)
		}
	}
}

// withScopeStack runs fn under this goroutine's projection-registry lock
// and returns fn's result, or T's zero value when this goroutine has no
// active host call. Centralizing the lookup avoids repeating the locking
// shape at every registry query.
func withScopeStack[T any](m *Marshal, fn func(*callScopeStack) T) T {
	var zero T
	st, ok := m.ownStack()
	if !ok {
		return zero
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	return fn(st)
}

// projectedForScript returns the canonical merge state already registered
// for a script container on this goroutine, preferring the innermost
// scope. During a merge this identity lookup is what keeps a child
// container's existing host projection canonical: re-projecting it would
// install an unregistered copy into its parent.
func (m *Marshal) projectedForScript(v runtime.Value) *projEntry {
	u := runtime.Unwrap(v)
	return withScopeStack(m, func(s *callScopeStack) *projEntry {
		for i := len(s.scriptScopes) - 1; i >= 0; i-- {
			if e, ok := s.scriptScopes[i][v]; ok {
				return e
			}
			if e, ok := s.scriptScopes[i][u]; ok {
				return e
			}
		}
		return nil
	})
}

// projectedReflectValue adapts the canonical host projection of a script
// container to the target type when possible.
func (m *Marshal) projectedReflectValue(v runtime.Value, typ reflect.Type) (reflect.Value, bool) {
	e := m.projectedForScript(v)
	if e == nil {
		return reflect.Value{}, false
	}
	rv := e.rv
	for rv.IsValid() && rv.Kind() == reflect.Interface {
		rv = rv.Elem()
	}
	if !rv.IsValid() || !rv.Type().AssignableTo(typ) {
		return reflect.Value{}, false
	}
	return rv, true
}

// projectedVal returns the merge state registered for the host
// container an `any` parameter is receiving — the projection an outer
// call on this goroutine handed in — else nil.
func (m *Marshal) projectedVal(rv reflect.Value) *projEntry {
	for rv.IsValid() && rv.Kind() == reflect.Interface {
		rv = rv.Elem()
	}
	var p uintptr
	if !rv.IsValid() || (rv.Kind() != reflect.Map && rv.Kind() != reflect.Slice) || rv.IsNil() {
		return nil
	}
	p = rv.Pointer()
	return withScopeStack(m, func(s *callScopeStack) *projEntry {
		for i := len(s.scopes) - 1; i >= 0; i-- {
			if e, ok := s.scopes[i][p]; ok {
				// a sub-slice projection shares its parent's leading
				// address — `{{f (slice . 0 1)}}` — but the script value it
				// stands for must have the projection's length, else the
				// callback would see the range it was not given.
				if ss, ok := e.sv.(*runtime.Slice); ok && int64(rv.Len()) != ss.Len() {
					continue
				}
				s.used[p] = true
				return e
			}
		}
		if rv.Kind() != reflect.Slice {
			return nil
		}
		// a windowed sub-slice projection resolves by range: its address is
		// base + idx*elemSize of a registered parent's backing. The view
		// shares the parent's Elems, so element writes reach it.
		for _, r := range s.slices {
			if r.elemSize == 0 || p < r.base || (p-r.base)%r.elemSize != 0 {
				continue
			}
			idx := int((p - r.base) / r.elemSize)
			if idx < 0 || idx+rv.Len() > r.n {
				continue
			}
			s.used[r.base] = true
			return &projEntry{sv: r.v.Reslice(int64(idx), int64(idx+rv.Len()), int64(idx+rv.Len()), r.v.Typ, true), rv: rv}
		}
		return nil
	})
}

// noteScriptCallback marks a mutation barrier: a script callback may have
// written through captured state even when no projected container was an
// argument. Struct projections created before the barrier refresh when
// conversion identity next sees them.
func (m *Marshal) noteScriptCallback() {
	st, ok := m.ownStack()
	if !ok {
		return
	}
	st.mu.Lock()
	st.scriptEpoch++
	st.mu.Unlock()
}

// projectionStale reports whether key's projection predates the latest
// script-callback mutation barrier on this goroutine.
func (m *Marshal) projectionStale(walk *runtime.Walk, key structProjectionKey) bool {
	fresh, ok := walk.Meta(key)
	if !ok {
		return true
	}
	return fresh.(uint64) < m.currentScriptEpoch()
}

// markProjectionFresh records that key's projection was refreshed at the
// current script epoch.
func (m *Marshal) markProjectionFresh(walk *runtime.Walk, key structProjectionKey) {
	walk.SetMeta(key, m.currentScriptEpoch())
}

func (m *Marshal) currentScriptEpoch() uint64 {
	st, ok := m.ownStack()
	if !ok {
		return 0
	}
	st.mu.Lock()
	epoch := st.scriptEpoch
	st.mu.Unlock()
	return epoch
}

type activeProjection struct {
	recv runtime.Value
	out  any
}

// beginActiveProjection marks a struct projection as under construction
// until the returned func runs. Only active projections cross conversion
// walks; completed ones would be stale copies.
func (m *Marshal) beginActiveProjection(key structProjectionKey, recv runtime.Value, out any, walk *runtime.Walk) func() {
	st, ok := m.ownStack()
	if !ok {
		return func() {}
	}
	s := st
	s.mu.Lock()
	if s.active == nil {
		s.active = map[structProjectionKey]activeProjection{}
	}
	s.active[key] = activeProjection{recv: recv, out: out}
	walk.SetMeta(key, s.scriptEpoch)
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		delete(s.active, key)
		s.mu.Unlock()
	}
}

// activeProjectionHit reports whether key names a projection still being
// built on this goroutine. It must be returned as is even when stale:
// refreshing it would invoke the same method recursively.
func (m *Marshal) activeProjectionHit(key structProjectionKey) bool {
	return m.stackFlag(func(s *callScopeStack) bool {
		_, ok := s.active[key]
		return ok
	})
}

// retainProjectionOrig keeps a projected struct's script original alive
// for the owning host call. Unlike the projection-identity walk, this is
// not a conversion cache, so retaining it cannot serve stale values.
func (m *Marshal) retainProjectionOrig(v runtime.Value) {
	st, ok := m.ownStack()
	if !ok {
		return
	}
	s := st
	s.mu.Lock()
	if s.originals == nil {
		s.originals = map[runtime.Value]bool{}
	}
	s.originals[v] = true
	s.mu.Unlock()
}

// projKey renders a script map key for the merge snapshots. Any
// deterministic form works — the repr compares a key only to its own
// earlier self.
func projKey(k runtime.Value) string {
	key := runtime.IfaceKeyOf(k)
	rv := reflect.ValueOf(key)
	if rv.Kind() == reflect.Pointer && !rv.IsNil() {
		return fmt.Sprintf("%T@%x", key, rv.Pointer())
	}
	return fmt.Sprintf("%T:%#v", key, key)
}

// hostKey is projKey for the host side of a projection.
func hostKey(rv reflect.Value) string {
	for rv.Kind() == reflect.Interface && !rv.IsNil() {
		rv = rv.Elem()
	}
	if !rv.IsValid() {
		return "<nil>"
	}
	if rv.Kind() == reflect.Pointer && !rv.IsNil() {
		return fmt.Sprintf("%T@%x", rv.Interface(), rv.Pointer())
	}
	v := rv.Interface()
	return fmt.Sprintf("%T:%#v", v, v)
}

// scriptSnap records a script map's key->value set.
func scriptSnap(s *runtime.Map) map[string]runtime.Value {
	out := make(map[string]runtime.Value, s.Len())
	for i := 0; i < s.Len(); i++ {
		k, v := s.At(i)
		out[projKey(k)] = v
	}
	return out
}

// elemSnap records the elements of a script slice that is a copy of the
// host one. Bytes and the elements of a view are shared with the host.
func elemSnap(s *runtime.Slice) []runtime.Value {
	if s.CompactBytes() || s.Virtual() || s.Host.IsValid() {
		return nil
	}
	return slices.Clone(s.Elems())
}

// scriptWrote reports whether script code replaced the scalar old by the
// scalar cur. Everything else is merged by what it holds.
func scriptWrote(cur, old runtime.Value) bool {
	for _, v := range []runtime.Value{cur, old} {
		switch runtime.Unwrap(v).(type) {
		case string, bool, int64, uint64, float64:
		default:
			return false
		}
	}
	return scalarPayload(cur) != scalarPayload(old)
}

// hostSnap records a host map's key set.
func hostSnap(rv reflect.Value) map[string]bool {
	out := make(map[string]bool, rv.Len())
	it := rv.MapRange()
	for it.Next() {
		out[hostKey(it.Key())] = true
	}
	return out
}

// sameSlot reports whether the script value at a key reads unchanged
// since the snapshot — a scalar whose payload is equal — versus a
// write that replaced it. Containers always report false: their
// writes land inside, which the per-child merge handles.
func sameSlot(cur, old runtime.Value) bool {
	pa, pb := scalarPayload(cur), scalarPayload(old)
	if pa == nil || pb == nil {
		return false
	}
	switch runtime.Unwrap(pa).(type) {
	case *runtime.Map, *runtime.Slice, *runtime.Struct, *runtime.Cell:
		// writes land inside the pointee — the per-child merge
		// decides whether the entry still matches its projection.
		return false
	}
	return pa == pb
}
