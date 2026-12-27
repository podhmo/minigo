package hostbridge

import (
	"go/ast"
	"reflect"
	"sort"

	"github.com/podhmo/minigo/internal/runtime"
)

// structProjectionKey separates a struct value's projection from a
// pointer's projection: Go's method set depends on which one crossed the
// interface, so they must not fold into one cached host object.
type structProjectionKey struct {
	s         *runtime.Struct
	valueRecv bool
	names     string // memberNames.id of the template run it serves
}

// structProjectionPlan is the reflect shape and member mapping of one
// script struct's host projection.
type structProjectionPlan struct {
	typ       reflect.Type
	fidx      []int
	mnames    []string
	pnames    []string
	pitems    map[string]promMember
	valueRecv bool
}

// structDataHost marshals a script struct (or a pointer to one) for a
// host `any` parameter as a *struct{...} fabricated by
// reflect.StructOf: the type's exported fields plus its exported
// methods as `any` fields, so a member the type does not offer reports
// like gc — "can't evaluate field X in type ..." — where a map
// projection would read the miss as an absent key and print
// <no value>.
//
// A field carries its member deepHost'd; a method matching the
// template-callable shape (niladic; 1 result, or 2 with error last) is
// invoked at marshal time and its result stands in — text/template's
// evalField does not call what it finds, so Go's field-access call is
// replayed here. While a template runs only the methods its templates name
// are invoked. The marshal's budget caps these calls; on exhaustion,
// a pointer-receiver method on a value receiver, and any non-matching
// shape, the bound function value stays verbatim. A call that fails —
// panic, or a non-nil error result — leaves the field nil, printing
// <no value> as the dropped map entry did before. Members promoted
// through embedded fields join the projection by promotedData — gc
// resolves them through the interface boundary — and unexported
// members are absent, matching Go's can't-evaluate and
// unexported-field errors as a missing field.
func structDataHost(recv runtime.Value, s *runtime.Struct, vc runtime.VMCaller, h *HostMarshal) any {
	_, valueRecv := recv.(*runtime.Struct)
	key := structProjectionKey{s: s, valueRecv: valueRecv, names: h.names.id()}
	if old, ok := h.Walk.Seen(key); ok {
		// Conversion identity shares the projection until a script callback
		// creates a mutation barrier. After one, refresh the object in place
		// so a callback that mutates and returns the same struct does not
		// serve the pre-callback field values. A projection still under
		// construction is returned as is: refreshing it would recurse into
		// the method currently being marshaled.
		if h.filling[key] || h.M.activeProjectionHit(key) || !h.M.projectionStale(h.Walk, key) {
			return old
		}
		if h.refreshStructProjection(old, recv, s, vc) {
			h.M.markProjectionFresh(h.Walk, key)
			return old
		}
		// Promoted members depend on embedded values: initializing a nil
		// embedded pointer can enlarge the projection's shape. The old
		// host object cannot grow fields, so fall through and mint the
		// current shape rather than returning a projection known to be
		// missing members.
	}
	plan := planStructProjection(recv, s, vc)
	out := newStructProjection(plan.typ, recv)
	h.Walk.Register(key, out.Interface())
	// Keep the receiver itself on the walk for cyclic conversion identity;
	// the call scope separately owns it for round-trips that outlive one
	// conversion or merge pass.
	h.Walk.Register(recv, out.Interface())
	RecordStructOrig(out.Interface(), recv)
	h.M.retainProjectionOrig(recv)
	endActive := h.M.beginActiveProjection(key, recv, out.Interface(), h.Walk)
	defer endActive()
	if h.filling == nil {
		h.filling = map[runtime.Value]bool{}
	}
	h.filling[key] = true
	defer delete(h.filling, key)
	fillStructProjection(out.Elem(), plan, recv, s, vc, h, true)
	return out.Interface()
}

// refreshStructProjection rewrites an existing projection from the
// script struct's current values. ok is false when the cached projection
// came from the other receiver shape (value vs pointer), whose method set
// is a different reflect type.
func (h *HostMarshal) refreshStructProjection(old any, recv runtime.Value, s *runtime.Struct, vc runtime.VMCaller) bool {
	rv := reflect.ValueOf(old)
	if !rv.IsValid() || rv.Kind() != reflect.Pointer || rv.IsNil() || rv.Elem().Kind() != reflect.Struct {
		return false
	}
	plan := planStructProjection(recv, s, vc)
	ev := rv.Elem()
	if ev.Type() != plan.typ {
		return false
	}
	if h.filling == nil {
		h.filling = map[runtime.Value]bool{}
	}
	_, valueRecv := recv.(*runtime.Struct)
	key := structProjectionKey{s: s, valueRecv: valueRecv, names: h.names.id()}
	h.filling[key] = true
	defer delete(h.filling, key)
	fillStructProjection(ev, plan, recv, s, vc, h, false)
	return true
}

// planStructProjection computes the exported member shape structDataHost
// fabricates for recv. The plan is deterministic for one script value and
// receiver form, so a merge can tell whether a cached projection is
// compatible before refreshing it.
func planStructProjection(recv runtime.Value, s *runtime.Struct, vc runtime.VMCaller) structProjectionPlan {
	td := s.Def
	var sfs []reflect.StructField
	var fidx []int
	var mnames []string
	declared := map[string]bool{}
	if td != nil {
		for i, name := range td.Fields {
			if i < len(s.Fields) && ast.IsExported(name) {
				sfs = append(sfs, reflect.StructField{Name: name, Type: anyType})
				fidx = append(fidx, i)
				declared[name] = true
			}
		}
		for name := range td.Methods {
			if ast.IsExported(name) {
				mnames = append(mnames, name)
				declared[name] = true
			}
		}
	}
	sort.Strings(mnames)
	for _, name := range mnames {
		sfs = append(sfs, reflect.StructField{Name: name, Type: anyType})
	}
	// a value receiver excludes pointer receivers from the method set,
	// exactly as Go does — a *runtime.Struct recv is the struct value,
	// anything else is a pointer carrying its ref.
	_, valueRecv := recv.(*runtime.Struct)
	// members promoted through embedded fields resolve through the
	// interface boundary in gc — `{{.C.Hidden}}` on an embed-receiving
	// *T — so they join the projection as direct members.
	pnames, pitems := promotedData(s, td, vc, !valueRecv, declared)
	for _, name := range pnames {
		sfs = append(sfs, reflect.StructField{Name: name, Type: anyType})
	}
	if len(sfs) == 0 {
		// a zero-size struct projects to a shared address (reflect.New
		// of struct{} returns zerobase), so every empty-exported type
		// would collide in structOrigs and fold to the newest orig — a
		// blank field keeps each projection's pointer distinct without
		// adding a member template field syntax can reach.
		sfs = append(sfs, reflect.StructField{Name: "_", Type: reflect.TypeFor[int64](), PkgPath: "github.com/podhmo/minigo/internal/vm"})
	}
	return structProjectionPlan{
		typ:       reflect.StructOf(sfs),
		fidx:      fidx,
		mnames:    mnames,
		pnames:    pnames,
		pitems:    pitems,
		valueRecv: valueRecv,
	}
}

// fillMethodSlot evaluates one method slot. Refresh first clears the
// slot, so a failed re-evaluation cannot leave the previous result behind.
func fillMethodSlot(fv reflect.Value, initial bool, m *runtime.Function, fill func(reflect.Value)) {
	if !initial && !refreshableMethod(m) {
		return
	}
	if !initial && fv.CanSet() {
		fv.SetZero()
	}
	fill(fv)
}

// fillStructProjection writes one projection's exported fields, methods
// and promoted members. Initial projection zeroes every writable field so
// a failed member reads as the same dropped entry a fresh projection would
// have. Refresh rewrites data members and expression-only methods.
// Methods with possible side effects keep their first result rather than
// duplicating writes; pure getters reflect post-callback data.
func fillStructProjection(ev reflect.Value, plan structProjectionPlan, recv runtime.Value, s *runtime.Struct, vc runtime.VMCaller, h *HostMarshal, methods bool) {
	for i := 0; i < ev.NumField(); i++ {
		if !methods && i >= len(plan.fidx) {
			break // method and promoted slots handle their own refresh rule
		}
		if fv := ev.Field(i); fv.CanSet() {
			fv.SetZero()
		}
	}
	if !methods {
		base := len(plan.fidx) + len(plan.mnames)
		for j, name := range plan.pnames {
			it := plan.pitems[name]
			if it.hm || it.m != nil {
				continue
			}
			if fv := ev.Field(base + j); fv.CanSet() {
				fv.SetZero()
			}
		}
	}
	for j, i := range plan.fidx {
		if fv := h.M.DeepHost(s.Fields[i], vc, h); fv != nil {
			ev.Field(j).Set(reflect.ValueOf(fv))
		}
	}
	td := s.Def
	if td == nil {
		return
	}
	for k, name := range plan.mnames {
		m := td.Methods[name]
		fillMethodSlot(ev.Field(len(plan.fidx)+k), methods, m, func(fv reflect.Value) {
			h.projMethod(fv, m, recv, m.PtrRecv && plan.valueRecv || !h.names.wants(name), vc)
		})
	}
	for j, name := range plan.pnames {
		fv := ev.Field(len(plan.fidx) + len(plan.mnames) + j)
		it := plan.pitems[name]
		switch {
		case it.hm:
			if methods {
				h.projHostMethod(fv, it.hv, !h.names.wants(name))
			}
		case it.hv.IsValid():
			fv.Set(it.hv)
		case it.m != nil:
			fillMethodSlot(fv, methods, it.m, func(fv reflect.Value) {
				h.projMethod(fv, it.m, it.recv, !h.names.wants(name), vc)
			})
		default:
			if hv := h.M.DeepHost(it.fv, vc, h); hv != nil {
				fv.Set(reflect.ValueOf(hv))
			}
		}
	}
}
