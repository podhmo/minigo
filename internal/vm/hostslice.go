// hostslice.go delegates the host-slice operations that moved to
// internal/hostbridge: the exported names keep their vm.* spelling for
// embedders (slices helpers, sort intrinsics, append/copy builtins).
package vm

import (
	"sort"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
)

// HostSliceOf reports whether x — a bare box, a variable cell holding
// one, or a Named tag over either — carries a host slice, and returns the
// box and the slice itself.
func HostSliceOf(x runtime.Value) (*runtime.GoValue, hostbridge.Value, bool) {
	return hostbridge.HostSliceOf(x)
}

// UnboxHostSlice reads a boxed host slice as the script slice of the same
// shape (an unnamed []E, as for any host slice that is not named): a
// snapshot — element writes into it do not reach the host. A nil host
// slice reads as a typed nil. ok is false when x holds no host slice.
func UnboxHostSlice(x runtime.Value) (runtime.Value, bool) {
	return hostbridge.UnboxHostSlice(x)
}

// StoreHostSlice writes the elements of snap — a snapshot UnboxHostSlice
// returned for host that an in-place operation reordered — back into the
// host slice's own backing.
func StoreHostSlice(vc runtime.VMCaller, host, snap runtime.Value) error {
	return marshalHost.StoreHostSlice(vc, host, snap)
}

// ReboxHostSlice gives res, a slice result an intrinsic computed from
// snap (the snapshot of host), the host slice type again when it is a
// slice of the snapshot's own type: slices.Clone(ip) is a net.IP. A result
// that shares the snapshot's backing (slices.Compact, Delete) views the
// host backing the same way, so later writes reach it; any other result
// is a fresh host slice. Everything else passes through.
func ReboxHostSlice(vc runtime.VMCaller, host, snap, res runtime.Value) runtime.Value {
	return marshalHost.ReboxHostSlice(vc, host, snap, res)
}

// AppendHostSlice is append(host, add...) on a boxed host slice: it grows
// the host slice itself, so an append within capacity writes the shared
// backing as in Go, and the result keeps the host type.
func AppendHostSlice(vc runtime.VMCaller, host runtime.Value, add []runtime.Value) (runtime.Value, error) {
	return marshalHost.AppendHostSlice(vc, host, add)
}

// CopyIntoHostSlice is copy(host, src) with src already read as elements:
// it writes the host backing and reports how many elements it copied.
func CopyIntoHostSlice(vc runtime.VMCaller, host runtime.Value, src []runtime.Value) (int, error) {
	return marshalHost.CopyIntoHostSlice(vc, host, src)
}

// hostSliceConv converts x to the host slice type of td (a bound named
// slice such as net.IP).
func (v *VM) hostSliceConv(td *runtime.TypeDef, x runtime.Value) (runtime.Value, bool, error) {
	return marshalHost.HostSliceConv(v, td, x)
}

// assignHostSlice assigns between an unnamed []E and a named host slice
// type over E, sharing x's elements; ok is false for any other pair.
func (v *VM) assignHostSlice(x runtime.Value, td *runtime.TypeDef) (runtime.Value, bool) {
	if r, ok := v.assignHostBytes(x, td); ok {
		return r, true
	}
	return v.assignSliceView(x, td)
}

// assignOperand splits x into its payload and the type its tag or typed nil
// declares, nil for an untagged value.
func assignOperand(x runtime.Value) (src *runtime.TypeDef, val runtime.Value, isNil bool) {
	val = x
	if n, ok := x.(*runtime.Named); ok {
		src, val = n.Typ, n.V
	}
	if tn, ok := val.(*runtime.TypedNil); ok {
		return tn.Typ, val, true
	}
	return src, val, false
}

// assignHostBytes assigns x to a slot of type td when one side is an
// unnamed []byte and the other a named host byte slice type (net.IP,
// json.RawMessage): identical underlying types assign without a
// conversion, and the result shares x's backing array. Named to named
// needs a conversion, so ok is false there, as it is for any other pair
// and for a slice only a copy could carry over.
func (v *VM) assignHostBytes(x runtime.Value, td *runtime.TypeDef) (runtime.Value, bool) {
	src, val, isNil := assignOperand(x)
	if rt := hostByteSliceType(v.peelNamed(td)); rt != nil {
		s, isSlice := val.(*runtime.Slice)
		if isSlice && src == nil {
			src = s.Typ
		}
		if !isSlice && !isNil || src != nil && !v.unnamedBytes(src) {
			return nil, false
		}
		if isNil {
			return &runtime.TypedNil{Typ: td}, true
		}
		gv, ok := hostbridge.ShareByteSlice(s, rt)
		if !ok {
			return nil, false
		}
		return runtime.Tag(td, gv), true
	}
	if !v.unnamedBytes(td) {
		return nil, false
	}
	if isNil {
		if hostByteSliceType(v.peelNamed(src)) == nil {
			return nil, false
		}
		return &runtime.TypedNil{Typ: td}, true
	}
	_, rv, ok := hostbridge.HostSliceOf(val)
	if !ok || rv.Type().Elem() != hostbridge.TypeForOf[byte]() {
		return nil, false
	}
	if rv.IsNil() {
		return &runtime.TypedNil{Typ: td}, true
	}
	return runtime.NewByteSlice(rv.Bytes(), td), true
}

// WithSortableView calls fn with a host copy of x when x is a view
// (sort.IntSlice(xs)) whose host type is a sort.Interface; the script slice
// takes the elements fn moved. done is false for any other value.
func WithSortableView(vc runtime.VMCaller, x runtime.Value, fn func(sort.Interface)) (done bool, err error) {
	s, rt, ok := hostbridge.SliceViewOf(x)
	if !ok || !rt.Implements(hostbridge.TypeForOf[sort.Interface]()) {
		return false, nil
	}
	return true, marshalHost.CallWithView(vc, s, rt, func(host hostbridge.Value) {
		fn(host.Interface().(sort.Interface))
	})
}

// sliceViewMember binds method name of a view: the value's own methods
// first, then the pointer methods a variable at recv adds.
func (v *VM) sliceViewMember(recv runtime.Value, s *runtime.Slice, rt hostbridge.Type, name string) (runtime.Value, bool) {
	fn, tm, ok := marshalHost.ViewMethod(v, s, rt, name)
	if !ok {
		return v.hostAddrMethod(recv, rt, name)
	}
	return &runtime.BuiltinFunc{
		Name: name,
		Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			return callReflectFunc(name, fn, vc, args)
		},
		Target: fn.Interface(),
		Method: &tm,
	}, true
}

// assignSliceView assigns x to a slot of type td when one side is an
// unnamed []E and the other a host slice type over E that views script
// slices (sort.IntSlice, see [hostbridge.ViewedSliceType]): the same
// assignability rule as [VM.assignHostBytes], sharing the script elements.
func (v *VM) assignSliceView(x runtime.Value, td *runtime.TypeDef) (runtime.Value, bool) {
	src, val, isNil := assignOperand(x)
	if src == nil {
		src = declaredTag(x)
	}
	host, plain := v.peelNamed(td), src
	if s, ok := val.(*runtime.Slice); ok && plain == nil {
		plain = s.Typ
	}
	toHost := hostbridge.ViewedSliceType(host) != nil
	if !toHost {
		host, plain = v.peelNamed(src), td
	}
	rt := hostbridge.ViewedSliceType(host)
	if rt == nil || !v.unnamedSliceOf(plain, rt.Elem()) {
		return nil, false
	}
	if isNil {
		return &runtime.TypedNil{Typ: td}, true
	}
	s, ok := val.(*runtime.Slice)
	if !ok && !toHost {
		// a boxed host slice reads as a script slice whose element
		// writes reach the host array, like any unnamed one
		if val, ok = UnboxHostSlice(val); ok {
			if _, isNil := val.(*runtime.TypedNil); isNil {
				return &runtime.TypedNil{Typ: td}, true
			}
			s, ok = val.(*runtime.Slice)
		}
	}
	if !ok {
		return nil, false
	}
	if toHost {
		if s.Host.IsValid() && s.Host.Type().ConvertibleTo(rt) {
			return runtime.Tag(td, &runtime.GoValue{V: s.Host.Convert(rt).Interface()}), true
		}
		return runtime.Tag(td, s), true
	}
	return runtime.ReheaderSlice(s, td), true
}

// unnamedSliceOf reports whether td is the unnamed slice type []E for the
// host type et of E.
func (v *VM) unnamedSliceOf(td *runtime.TypeDef, et hostbridge.Type) bool {
	td = v.peelAlias(td)
	if td == nil || td.Kind != runtime.KindSlice || tagIsNamed(td) || runtime.ArrayTypedef(td) {
		return false
	}
	return v.isHostType(v.elemTypedef(v.topFrame(), td), et)
}

// isHostType reports whether td is the host type rt.
func (v *VM) isHostType(td *runtime.TypeDef, rt hostbridge.Type) bool {
	td = v.peelAlias(td)
	if td == nil {
		return false
	}
	if rt.Kind() == hostbridge.KindInterface {
		if rt.Name() == "" && rt.NumMethod() == 0 {
			return td.Kind == runtime.KindInterface && !tagIsNamed(td) && len(td.MReqs) == 0 ||
				td.Pkg == nil && td.Name == "any"
		}
		exact, decided := v.hostNamedIfaceExact(td, rt)
		return exact && decided
	}
	if td.Spec != nil {
		return false // a script type is no host type
	}
	if rt.Kind() == hostbridge.KindPointer && rt.Name() == "" {
		return td.Kind == runtime.KindPointer && !tagIsNamed(td) && v.isHostType(v.elemTypedef(v.topFrame(), td), rt.Elem())
	}
	if ht := hostTypedefIdentity(td); ht != nil {
		return ht == rt
	}
	switch rt.Kind() {
	case hostbridge.KindSlice:
		return rt.Name() == "" && v.unnamedSliceOf(td, rt.Elem())
	case hostbridge.KindMap:
		if rt.Name() != "" || td.Kind != runtime.KindMap || tagIsNamed(td) {
			return false
		}
		return v.isHostType(v.mapKeyTypedef(v.topFrame(), td), rt.Key()) && v.isHostType(v.elemTypedef(v.topFrame(), td), rt.Elem())
	}
	return hostbridge.HostBasicTypes[runtime.BasicNameOf(td)] == rt
}

// unnamedBytes reports whether td is the unnamed type []byte.
func (v *VM) unnamedBytes(td *runtime.TypeDef) bool {
	td = v.peelAlias(td)
	return td != nil && td.Kind == runtime.KindSlice && !tagIsNamed(td) &&
		!runtime.ArrayTypedef(td) && runtime.ByteTyp(v.peelAlias(v.elemTypedef(v.topFrame(), td)))
}

// hostByteSliceType is the host type of the bound typedef td when that is
// a named slice of bytes, nil otherwise.
func hostByteSliceType(td *runtime.TypeDef) hostbridge.Type {
	if td == nil || td.HostNew == nil {
		return nil
	}
	rt := runtime.HostType(td)
	if rt == nil || rt.Kind() != hostbridge.KindSlice || rt.Elem() != hostbridge.TypeForOf[byte]() {
		return nil
	}
	return rt
}

// hostSliceLiteral builds the literal td{...} of a host slice type.
func (v *VM) hostSliceLiteral(f *frame, td *runtime.TypeDef, rt hostbridge.Type, n int, kv bool, raw []runtime.Value) runtime.Value {
	return marshalHost.HostSliceLiteral(v.indexHooks(f), td, rt, n, kv, raw)
}
