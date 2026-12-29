package hostbridge

import (
	"maps"
	"reflect"

	"github.com/podhmo/minigo/internal/runtime"
)

// pull/sync: two-sided merge of a projected container between the
// script value and the host value it crossed as. Snapshots taken at
// registration and refreshed at every merge tell which side moved, so
// a pull applies only host-side deltas (a template's {{range}} sees
// the freshest host writes, a closure's script writes survive) and a
// sync applies only script-side deltas (the callee's host writes to
// the projection survive).

// pullProjected merges the host projection's changes into the script
// container just before a callback runs — host-side writes made since
// the last merge (a template's {{set}}, a helper writing the
// projection) land so the callback reads shared state like gc's
// would. Script-side writes survive: the snapshots gate deletions to
// keys present at the last merge, and a value the script rewrote
// stays. seen breaks self-referential containers (m["self"] = m).
func (m *Marshal) pullProjected(e *projEntry, vc runtime.VMCaller, seen map[runtime.Value]bool) {
	if seen[e.sv] {
		return
	}
	seen[e.sv] = true
	rv := e.rv
	for rv.IsValid() && rv.Kind() == reflect.Interface {
		rv = rv.Elem()
	}
	if !rv.IsValid() {
		return
	}
	switch s := e.sv.(type) {
	case *runtime.Map:
		if rv.Kind() != reflect.Map || rv.IsNil() {
			return
		}
		krt := rv.Type().Key()
		disps, _ := s.SnapshotKeys()
		nanScript := 0
		for _, dk := range disps {
			if nanKey(dk) {
				nanScript++
			}
		}
		for _, dk := range disps {
			if _, tracked := e.snap[projKey(dk)]; !tracked {
				continue // script-added since the merge — keep
			}
			hk, err := m.projectionMapKey(dk, krt, vc)
			if err != nil || !rv.MapIndex(hk).IsValid() {
				s.Delete(dk) // a key the merge knew and the host dropped
			}
		}
		it := rv.MapRange()
		nanSeen := 0
		wrote := map[string]runtime.Value{}
		for it.Next() {
			hk, ev := it.Key(), it.Value()
			sk := goSlotKeyValueOf(hk)
			if nanReflectKey(hk) {
				// a NaN key never resolves under Get — one existing
				// script NaN entry stands for each host one; extra
				// host NaN keys still insert like gc's repeated
				// inserts would.
				nanSeen++
				if nanSeen <= nanScript {
					continue
				}
			}
			cur, has := s.Get(sk)
			if has {
				if old, ok := e.snap[projKey(sk)]; ok && !sameSlot(cur, old) && !isContainerVal(cur) {
					// the script rewrote this key — script wins, and
					// stays ahead of the host until a sync
					wrote[projKey(sk)] = old
					continue
				}
			}
			m.pullElem(cur, has, sk, s, ev, vc, seen)
		}
		e.host = hostSnap(rv)
		// snapshot only the keys the host actually mirrors — folding a
		// script-side add into snap would let sync skip its push, and
		// the next pull would then drop it as host-deleted.
		snap := map[string]runtime.Value{}
		for i := 0; i < s.Len(); i++ {
			dk, dv := s.At(i)
			if nanKey(dk) {
				// MapIndex/Get can never find a NaN key — keep the
				// existing entry snapshotted so sync leaves it alone.
				snap[projKey(dk)] = dv
				continue
			}
			if hk, err := m.projectionMapKey(dk, krt, vc); err == nil && rv.MapIndex(hk).IsValid() {
				snap[projKey(dk)] = dv
			}
		}
		maps.Copy(snap, wrote)
		e.snap = snap
	case *runtime.Slice:
		if rv.Kind() != reflect.Slice {
			return
		}
		for i := 0; i < rv.Len() && int64(i) < s.Len(); i++ {
			cur := s.Elem(int64(i))
			if i < len(e.elems) && scriptWrote(cur, e.elems[i]) {
				continue // script wins, as for a map key
			}
			m.pullElem(cur, true, nil, s, rv.Index(i), vc, seen, i)
			if i < len(e.elems) {
				e.elems[i] = s.Elem(int64(i))
			}
		}
	}
}

// nanKey reports a script-side NaN key (float or complex with a NaN
// component) — CanonicalKey never stores it under a stable key.
func nanKey(k runtime.Value) bool {
	switch x := runtime.Unwrap(k).(type) {
	case float64:
		return x != x
	case float32:
		return x != x
	case complex128:
		return real(x) != real(x) || imag(x) != imag(x)
	case complex64:
		return real(x) != real(x) || imag(x) != imag(x)
	}
	return false
}

// nanReflectKey is nanKey for a host map key.
func nanReflectKey(rv reflect.Value) bool {
	switch rv.Kind() {
	case reflect.Float32, reflect.Float64:
		return rv.Float() != rv.Float()
	case reflect.Complex64, reflect.Complex128:
		c := rv.Complex()
		return real(c) != real(c) || imag(c) != imag(c)
	}
	return false
}

// isContainerVal reports whether v unwraps to a script map or slice.
func isContainerVal(v runtime.Value) bool {
	switch runtime.Unwrap(v).(type) {
	case *runtime.Map, *runtime.Slice:
		return true
	}
	return false
}

// pullElem folds one host element/entry into the script container: a
// nested container recurses (keeping the script value's identity and
// registering the new host child), an unchanged scalar keeps its tag,
// anything else is replaced.
func (m *Marshal) pullElem(cur runtime.Value, has bool, sk runtime.Value, parent runtime.Value, ev reflect.Value, vc runtime.VMCaller, seen map[runtime.Value]bool, idxs ...int) {
	if ev.Kind() == reflect.Interface && !ev.IsNil() {
		ev = ev.Elem()
	}
	if ev.Kind() == reflect.Map || ev.Kind() == reflect.Slice {
		var inner runtime.Value
		if u := runtime.Unwrap(cur); u != nil {
			switch u.(type) {
			case *runtime.Map, *runtime.Slice:
				inner = u
			}
		}
		if inner != nil {
			ce := m.projectedVal(ev)
			if ce == nil {
				ce = &projEntry{sv: inner, rv: ev}
			}
			m.pullProjected(ce, vc, seen)
			m.registerProjected(inner, ev.Interface())
			return
		}
	}
	if has && unchangedScalar(cur, ev) {
		return
	}
	nv := GoSlotValueOf(ev)
	switch p := parent.(type) {
	case *runtime.Map:
		if has {
			p.Insert(sk, retagElem(cur, nv))
		} else {
			p.Insert(sk, nv)
			// a host-added container registers so a callback handed it
			// resolves back to the script value.
			m.registerProjected(nv, ev.Interface())
		}
	case *runtime.Slice:
		p.SetElem(int64(idxs[0]), retagElem(cur, nv))
	}
}

// syncProjected merges script container changes into the host projection
// the host keeps reading after the call, so template {{range}} sees the
// callback's writes like gc's shared map would. Host-side writes survive:
// deletes apply only to keys the merge knew, untouched values stay, and a
// registered child keeps its canonical projection.
func (m *Marshal) syncProjected(e *projEntry, vc runtime.VMCaller) {
	seen := map[*projEntry]bool{e: true}
	m.syncProjectedSeen(e, vc, seen)
}

func (m *Marshal) syncProjectedSeen(e *projEntry, vc runtime.VMCaller, seen map[*projEntry]bool) {
	rv := e.rv
	for rv.IsValid() && rv.Kind() == reflect.Interface {
		rv = rv.Elem()
	}
	if !rv.IsValid() {
		return
	}
	switch s := e.sv.(type) {
	case *runtime.Map:
		if rv.Kind() != reflect.Map || rv.IsNil() {
			return
		}
		krt, ert := rv.Type().Key(), rv.Type().Elem()
		for _, mk := range rv.MapKeys() {
			if !e.host[hostKey(mk)] {
				continue // host-added since the merge — keep
			}
			if _, ok := s.Get(goSlotKeyValueOf(mk)); !ok {
				rv.SetMapIndex(mk, reflect.Value{})
			}
		}
		for i := 0; i < s.Len(); i++ {
			sk, sv := s.At(i)
			if old, ok := e.snap[projKey(sk)]; ok && sameSlot(sv, old) {
				continue // script left this entry alone — keep the host's
			}
			hk, err := m.projectionMapKey(sk, krt, vc)
			if err != nil {
				continue
			}
			hv, reused := m.projectedReflectValue(sv, ert)
			if reused {
				if isContainerVal(sv) {
					m.refreshProjectedEntry(m.projectedForScript(sv), vc, seen)
				}
			} else {
				var err error
				hv, err = m.ToReflect(sv, ert, vc)
				if err != nil {
					continue
				}
			}
			rv.SetMapIndex(hk, hv)
			m.registerProjected(sv, hv.Interface())
		}
		e.host = hostSnap(rv)
		e.snap = scriptSnap(s)
	case *runtime.Slice:
		if rv.Kind() != reflect.Slice {
			return
		}
		if s.Host.IsValid() && s.Host.Pointer() == rv.Pointer() {
			// the script slice's element stores already land on the
			// host backing — pushing stale Elems back would revert
			// writes the callee made through that same array.
			return
		}
		ert := rv.Type().Elem()
		for i := 0; i < rv.Len() && int64(i) < s.Len(); i++ {
			ev, reused := m.projectedReflectValue(s.Elem(int64(i)), ert)
			if reused {
				if isContainerVal(s.Elem(int64(i))) {
					m.refreshProjectedEntry(m.projectedForScript(s.Elem(int64(i))), vc, seen)
				}
			} else {
				var err error
				ev, err = m.ToReflect(s.Elem(int64(i)), ert, vc)
				if err != nil {
					continue
				}
			}
			if el := rv.Index(i); el.CanSet() {
				el.Set(ev)
				m.registerProjected(s.Elem(int64(i)), el.Interface())
			}
		}
		e.elems = elemSnap(s)
	}
}

// refreshProjectedEntry synchronizes one stale entry and the registered
// child containers reachable from it. seen suppresses recursive revisits:
// a cyclic container graph otherwise turns the dependency walk into an
// infinite recursion.
func (m *Marshal) refreshProjectedEntry(e *projEntry, vc runtime.VMCaller, seen map[*projEntry]bool) {
	if e == nil || seen[e] || !m.projectedContainerStale(e) {
		return
	}
	seen[e] = true
	m.syncProjectedSeen(e, vc, seen)
	m.markProjectedContainerFresh(e)
}

// mergeEntries marks the caller's stack as merging and collects the
// entries the pass will merge (usedOnly picks only consumed ones).
// A nested pass — a merge-time re-projection's own host calls re-entering
// sync/pull — returns nil so it cannot rework the same entries and feed
// the projection feedback loop (issue #1399). Callers defer endMerge.
func (m *Marshal) mergeEntries(usedOnly bool) (*callScopeStack, []*projEntry) {
	st, ok := m.ownStack()
	if !ok {
		return nil, nil
	}
	s := st
	s.mu.Lock()
	if s.merging > 0 {
		s.mu.Unlock()
		return nil, nil
	}
	s.merging++
	// Identity reuse lasts exactly one merge pass. Keeping the walk into a
	// later pass would cache containers beside the snapshot machinery and
	// could serve the pre-mutation copy again.
	s.walk = runtime.NewWalk()
	var es []*projEntry
	for i := range s.scopes {
		for p, e := range s.scopes[i] {
			if usedOnly && !s.used[p] {
				continue
			}
			es = append(es, e)
		}
	}
	s.mu.Unlock()
	return s, es
}

// endMerge releases the merge pass mergeEntries started.
func (m *Marshal) endMerge(s *callScopeStack) {
	s.mu.Lock()
	s.merging--
	if s.merging == 0 {
		s.walk = nil
	}
	s.mu.Unlock()
}

// syncRegistered mirrors every registered projection's script state
// into its host counterpart. A FuncMap func's writes reach the map by
// script identity — a closure mutating a captured map touches no arg —
// so after each callback every entry syncs, not just the resolved
// ones.
func (m *Marshal) syncRegistered(vc runtime.VMCaller) {
	m.noteScriptCallback()
	s, es := m.mergeEntries(false)
	if s == nil {
		return
	}
	defer m.endMerge(s)
	for _, e := range es {
		m.syncProjected(e, vc)
	}
}

// pullUsedEntries runs one last host->script merge on every consumed
// projection before the call's write-back finishes — a host write that
// landed after the last callback (or on a child only a callback held,
// never the arg itself) still reaches the script value.
func (m *Marshal) pullUsedEntries(vc runtime.VMCaller) {
	s, es := m.mergeEntries(true)
	if s == nil {
		return
	}
	defer m.endMerge(s)
	seen := map[runtime.Value]bool{}
	for _, e := range es {
		m.pullProjected(e, vc, seen)
	}
}

// projectedUsed reports whether a callback on this goroutine consumed
// the projection with this pointer — its script value is authoritative
// now, so write-back must not restore the host copy's stale contents.
func (m *Marshal) projectedUsed(p uintptr) bool {
	return m.stackFlag(func(s *callScopeStack) bool { return s.used[p] })
}

// projectionMapKey converts a script key with the same form the initial
// projection used.
func (m *Marshal) projectionMapKey(sk runtime.Value, krt reflect.Type, vc runtime.VMCaller) (reflect.Value, error) {
	if krt.Kind() == reflect.Interface {
		hk := reflect.New(krt).Elem()
		if uk := projectionInterfaceKey(sk); uk != nil {
			hk.Set(reflect.ValueOf(uk))
		}
		return hk, nil
	}
	return m.ToReflect(sk, krt, vc)
}

// projectedContainerStale reports whether a registered container projection
// predates the latest script mutation barrier.
func (m *Marshal) projectedContainerStale(e *projEntry) bool {
	return m.stackFlag(func(s *callScopeStack) bool { return e.epoch < s.scriptEpoch })
}

// markProjectedContainerFresh records a container projection as synchronized
// at the current script epoch.
func (m *Marshal) markProjectedContainerFresh(e *projEntry) {
	st, ok := m.ownStack()
	if !ok {
		return
	}
	st.mu.Lock()
	e.epoch = st.scriptEpoch
	st.mu.Unlock()
}

// refreshProjectedContainer synchronizes a reused container projection after
// a mutation barrier. Unlike a struct projection the host container is the
// object template already holds, so updating it in place preserves identity
// while making method-side writes visible.
func (m *Marshal) refreshProjectedContainer(v runtime.Value, out any, vc runtime.VMCaller) {
	m.refreshProjectedEntry(m.projectedForScript(v), vc, map[*projEntry]bool{})
}
