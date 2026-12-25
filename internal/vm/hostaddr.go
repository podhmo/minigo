package vm

import (
	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
)

// hostRefMember selects name on the untagged host value gv stored at ref:
// the value's own members first, then the pointer methods &x adds.
func (v *VM) hostRefMember(f *frame, ref runtime.Value, gv *runtime.GoValue, name string, site *bytecode.GlobalSite) (runtime.Value, bool) {
	if mv, ok := v.hostMember(f, gv.V, name, site); ok {
		return mv, true
	}
	return v.hostAddrMethod(ref, hostbridge.TypeOf(gv.V), name)
}

// hostAddrMethod binds the pointer-receiver method name of the host type
// rt to the variable at ref, as Go takes &x for x.M(): a host value is
// boxed by value (`raw = json.RawMessage("1")`), so its box alone cannot
// reach (*RawMessage).UnmarshalJSON. The call runs on a pointer to a copy
// of the current value and stores the pointee back. ok is false when rt
// has no such method, or when ref is no variable.
func (v *VM) hostAddrMethod(ref runtime.Value, rt hostbridge.Type, name string) (runtime.Value, bool) {
	if rt == nil || rt.Kind() == hostbridge.KindPointer {
		return nil, false // the box is the address already
	}
	switch r := ref.(type) {
	case *runtime.Cell:
		if td := r.DeclaredTyp(); td != nil && (td.Kind == runtime.KindInterface || td.IfaceBase) {
			return nil, false // &x is a *any there, which has no methods
		}
	case *runtime.FieldRef, *runtime.DerefRef:
	case *runtime.IndexRef:
		if r.Map() != nil {
			return nil, false // m[k] is not addressable
		}
	default:
		return nil, false
	}
	fn, m, ok := hostbridge.AddrMethod(rt, name, func(dst hostbridge.Value) func(hostbridge.Value) {
		cur, _ := runtime.Deref(ref)
		if n, ok := cur.(*runtime.Named); ok {
			if store, ok := marshalHost.LoadView(v, n, dst); ok {
				return func(rv hostbridge.Value) {
					if s, ok := store(rv); ok {
						runtime.SetRef(ref, runtime.Tag(n.Typ, s))
						return
					}
					runtime.SetRef(ref, hostAddrValue(n.Typ, rv))
				}
			}
		}
		if gv, ok := runtime.Unwrap(cur).(*runtime.GoValue); ok {
			if rv := hostbridge.RVOf(gv.V); rv.IsValid() && rv.Type() == rt {
				dst.Set(rv)
			}
		}
		return func(rv hostbridge.Value) {
			cur, _ := runtime.Deref(ref)
			var td *runtime.TypeDef
			switch x := cur.(type) {
			case *runtime.TypedNil:
				td = x.Typ
			case *runtime.Named:
				td = x.Typ
			}
			runtime.SetRef(ref, hostAddrValue(td, rv))
		}
	})
	if !ok {
		return nil, false
	}
	return &runtime.BuiltinFunc{
		Name: name,
		Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			return callReflectFunc(name, fn, vc, args)
		},
		Target: fn.Interface(),
		Method: &m,
	}, true
}

// hostAddrValue boxes rv, a value of a host type, under the tag td its
// variable carried; a nil slice or map is the typed nil a zero one holds.
func hostAddrValue(td *runtime.TypeDef, rv hostbridge.Value) runtime.Value {
	switch rv.Kind() {
	case hostbridge.KindSlice, hostbridge.KindMap:
		if rv.IsNil() {
			if td != nil {
				return &runtime.TypedNil{Typ: td}
			}
			if tn := hostbridge.HostNil(rv.Type()); tn != nil {
				return tn
			}
		}
	}
	box := &runtime.GoValue{V: rv.Interface()}
	if td != nil {
		return runtime.Tag(td, box)
	}
	return box
}

// promotedAddrMethod binds a pointer method promoted through an embedded
// host value boxed by value (`struct{ json.RawMessage }`) to the embedded
// field. A name the value's own method set answers stays with it.
func (v *VM) promotedAddrMethod(pr *promoted, name string) (runtime.Value, bool) {
	var rt hostbridge.Type
	switch x := pr.host.(type) {
	case *runtime.GoValue:
		rt = hostbridge.TypeOf(x.V)
	case *runtime.Named:
		_, rt, _ = hostbridge.SliceViewOf(x)
	case *runtime.TypedNil:
		rt = hostbridge.HostNilType(x.Typ)
	}
	if rt == nil || pr.hostRef == nil {
		return nil, false
	}
	if _, ok := rt.MethodByName(name); ok {
		return nil, false
	}
	return v.hostAddrMethod(pr.hostRef, rt, name)
}
