// sliceview.go is the script-side view of a host slice type whose
// elements are not bytes: sort.IntSlice(xs) over a script []int.
package hostbridge

import (
	"reflect"
	"sort"

	"github.com/podhmo/minigo/internal/runtime"
)

// A script []byte keeps its elements in a real byte array, so a host byte
// slice type is boxed over that same array (see ShareByteSlice). Any other
// script slice keeps one runtime.Value per element, which no host slice can
// alias. Converting one to a bound host slice type therefore keeps the
// script slice and only tags it: Named{T, *Slice} is a view, and every
// script operation (index, append, range, copy) runs on the shared backing.
// Only host code needs a real T: a method call or an argument gets a copy,
// and the elements the callee changed are written back afterwards.
//
// A T produced by the host stays a boxed host slice, and so do a literal
// T{...} and make(T, n), whose methods then need no copy. The slice types of
// the package sort are the exception (see bornView): their methods run on
// script elements anyway, so a script-made value is a view from the start and
// converting it back to []int shares too.

// ViewedSliceType is the host slice type T that td binds when a script
// slice converts to T as a view, nil otherwise: byte slices share their
// array instead, and an element that is no basic value has no lossless copy
// to hand to the host.
func ViewedSliceType(td *runtime.TypeDef) reflect.Type {
	if td == nil || td.HostNew == nil {
		return nil
	}
	rt := runtime.HostType(td)
	if rt != nil && rt.Kind() == reflect.Pointer && rt.Name() == "" {
		rt = rt.Elem() // HostNew spells *T
	}
	if rt == nil || rt.Kind() != reflect.Slice || rt.Elem() == reflect.TypeFor[byte]() || basicClass(rt.Elem().Kind()) == 0 {
		return nil
	}
	return rt
}

// SliceViewOf reports the script slice behind the view x and the host type
// it stands for. ok is false for every other value, boxed host slices
// included.
func SliceViewOf(x runtime.Value) (s *runtime.Slice, rt reflect.Type, ok bool) {
	n, isNamed := x.(*runtime.Named)
	if !isNamed {
		return nil, nil, false
	}
	if s, ok = n.V.(*runtime.Slice); !ok {
		return nil, nil, false
	}
	rt = ViewedSliceType(n.Typ)
	return s, rt, rt != nil
}

// bornView reports whether script code makes values of the host slice type
// rt as views: the types whose methods [sortMethod] runs without a copy.
func bornView(rt reflect.Type) bool {
	switch rt {
	case reflect.TypeFor[sort.IntSlice](), reflect.TypeFor[sort.StringSlice](), reflect.TypeFor[sort.Float64Slice]():
		return true
	}
	return false
}

// madeSlice is the value of type td for the host slice rv that a literal, a
// make or an append to nil just built and nothing else refers to.
func madeSlice(td *runtime.TypeDef, rv reflect.Value) runtime.Value {
	rt := rv.Type()
	if !bornView(rt) {
		return runtime.Tag(td, &runtime.GoValue{V: rv.Interface()})
	}
	full := rv.Slice(0, rv.Cap())
	elems := make([]runtime.Value, full.Len())
	for i := range elems {
		elems[i] = GoValueOf(full.Index(i))
	}
	return runtime.Tag(td, runtime.NewSlice(elems[:rv.Len()], UnnamedSliceTypedef(rt)))
}

// NilSliceView is the value an append to a nil of the bound type td starts
// from when its result is a view: a nil script slice under the tag td. ok is
// false when such an append grows a boxed host slice.
func NilSliceView(td *runtime.TypeDef, rt reflect.Type) (runtime.Value, bool) {
	if td.HostNew == nil || !bornView(rt) {
		return nil, false
	}
	return runtime.Tag(td, &runtime.TypedNil{Typ: UnnamedSliceTypedef(rt)}), true
}

// scalarMarshal converts the basic elements of a view, which need no VM.
var scalarMarshal = &Marshal{
	Materialize: func(u *runtime.UConst) (runtime.Value, error) { return runtime.UConstNative(u) },
	ConstArg:    func(*runtime.UConst, reflect.Type) (reflect.Value, bool, error) { return reflect.Value{}, false, nil },
}

// SliceViewHost is a host copy of the view x, for a consumer that only
// reads it (fmt). ok is false when x is no view.
func SliceViewHost(x runtime.Value) (any, bool) {
	s, rt, ok := SliceViewOf(x)
	if !ok {
		return nil, false
	}
	hv, err := scalarMarshal.ToReflect(s, rt, nil)
	if err != nil {
		return nil, false
	}
	return hv.Interface(), true
}

// viewCopy is a host copy of a script slice for one host call. It covers
// the slice's capacity, so a callee that appends in place writes the spare
// elements a script reslice can reach, as it would in Go.
type viewCopy struct {
	full *runtime.Slice // the script slice up to its capacity
	host reflect.Value  // the copy, with the length and capacity of the slice
	pre  reflect.Value  // what host held before the call
}

func (m *Marshal) copyView(s *runtime.Slice, rt reflect.Type, vc runtime.VMCaller) (*viewCopy, error) {
	n, c := int(s.Len()), int(s.Cap())
	full := s.Reslice(0, int64(c), int64(c), s.Typ, false)
	host := reflect.MakeSlice(rt, c, c)
	for i := range c {
		e := full.Elem(int64(i))
		if e == nil {
			continue // spare capacity nothing wrote yet
		}
		ev, err := m.ToReflect(e, rt.Elem(), vc)
		if err != nil {
			return nil, err
		}
		host.Index(i).Set(ev)
	}
	pre := reflect.MakeSlice(rt, c, c)
	reflect.Copy(pre, host)
	return &viewCopy{full: full, host: host.Slice(0, n), pre: pre}, nil
}

// writeBack stores the elements the callee changed into the script slice.
// An element it left alone keeps the script's value, which a callback may
// have rewritten meanwhile.
func (c *viewCopy) writeBack() {
	host := c.host.Slice(0, c.host.Cap())
	for i := range host.Len() {
		if ev := host.Index(i); !ev.Equal(c.pre.Index(i)) {
			c.full.SetElem(int64(i), retagElem(c.full.Elem(int64(i)), GoValueOf(ev)))
		}
	}
}

// CallWithView calls fn with a host copy of the view (s, rt) and writes the
// elements fn changed back to s, also when fn panics.
func (m *Marshal) CallWithView(vc runtime.VMCaller, s *runtime.Slice, rt reflect.Type, fn func(host reflect.Value)) error {
	c, err := m.copyView(s, rt, vc)
	if err != nil {
		return err
	}
	defer c.writeBack()
	fn(c.host)
	return nil
}

// ViewMethod binds method name of the view (s, rt) as a host func. ok is
// false when rt has no such method.
func (m *Marshal) ViewMethod(vc runtime.VMCaller, s *runtime.Slice, rt reflect.Type, name string) (fn reflect.Value, tm reflect.Method, ok bool) {
	tm, ok = rt.MethodByName(name)
	if !ok {
		return reflect.Value{}, tm, false
	}
	if f := sortMethod(s, rt, name); f != nil {
		return reflect.ValueOf(f), tm, true
	}
	ft := reflect.Zero(rt).Method(tm.Index).Type()
	return reflect.MakeFunc(ft, func(in []reflect.Value) (out []reflect.Value) {
		if err := m.CallWithView(vc, s, rt, func(host reflect.Value) {
			out = callMethod(host.Method(tm.Index), in)
		}); err != nil {
			panic(&runtime.Panic{Value: &runtime.GoValue{V: err}})
		}
		return out
	}), tm, true
}

// LoadView loads the view n into dst for a pointer-receiver method. The
// returned store takes the slice the method left there and writes changed
// elements back; it reports the script slice that now stands for it, or ok
// false when the method moved to another array (an append that grew), which
// the script slice no longer shares.
func (m *Marshal) LoadView(n *runtime.Named, dst reflect.Value) (store func(reflect.Value) (*runtime.Slice, bool), ok bool) {
	s, rt, ok := SliceViewOf(n)
	if !ok || dst.Type() != rt {
		return nil, false
	}
	c, err := m.copyView(s, rt, nil)
	if err != nil {
		return nil, false
	}
	dst.Set(c.host)
	return func(rv reflect.Value) (*runtime.Slice, bool) {
		c.writeBack()
		if rv.IsNil() || rv.Pointer() != c.host.Pointer() || rv.Cap() != c.host.Cap() {
			return nil, false
		}
		return s.Reslice(0, int64(rv.Len()), 0, s.Typ, false), true
	}, true
}

func callMethod(m reflect.Value, in []reflect.Value) []reflect.Value {
	if m.Type().IsVariadic() {
		return m.CallSlice(in)
	}
	return m.Call(in)
}

// sortMethod is the sort.Interface part of the package sort's own slice
// types, run on the script elements: a script heap or sort loop calls Less
// and Swap once per step, where a copy of the whole slice each time would
// make it quadratic. nil for any other type or method.
func sortMethod(s *runtime.Slice, rt reflect.Type, name string) any {
	if !bornView(rt) {
		return nil
	}
	var less func(i, j int) bool
	switch rt {
	case reflect.TypeFor[sort.IntSlice]():
		less = func(i, j int) bool { return viewElem[int64](s, i) < viewElem[int64](s, j) }
	case reflect.TypeFor[sort.StringSlice]():
		less = func(i, j int) bool { return viewElem[string](s, i) < viewElem[string](s, j) }
	case reflect.TypeFor[sort.Float64Slice]():
		less = func(i, j int) bool {
			a, b := viewElem[float64](s, i), viewElem[float64](s, j)
			return a < b || a != a && b == b
		}
	}
	switch name {
	case "Len":
		return func() int { return int(s.Len()) }
	case "Less":
		return less
	case "Swap":
		return func(i, j int) {
			a, b := s.Elem(int64(i)), s.Elem(int64(j))
			s.SetElem(int64(i), b)
			s.SetElem(int64(j), a)
		}
	}
	return nil
}

func viewElem[T any](s *runtime.Slice, i int) T {
	return scalarPayload(s.Elem(int64(i))).(T)
}
