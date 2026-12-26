// sliceview.go is the script-side view of a host slice type whose
// elements are not bytes: sort.IntSlice(xs) over a script []int.
package hostbridge

import (
	"reflect"
	"slices"
	"sort"
	"unsafe"

	"github.com/podhmo/minigo/internal/runtime"
)

// A script []byte keeps its elements in a real byte array, so a host byte
// slice type is boxed over that same array (see ShareByteSlice). Any other
// script slice keeps one runtime.Value per element, which no host slice can
// alias. Converting one to a bound host slice type therefore keeps the
// script slice and only tags it: Named{T, *Slice} is a view, and every
// script operation (index, append, range, copy) runs on the shared backing.
// Only host code needs a real T: a method call or an argument gets a copy,
// and the elements the callee changed are written back afterwards. Elements
// that are slices or maps are copied and written back the same way (see
// viewCopier).
//
// A T produced by the host stays a boxed host slice, and so do a literal
// T{...} and make(T, n), whose methods then need no copy. The slice types of
// the package sort are the exception (see bornView): their methods run on
// script elements anyway, so a script-made value is a view from the start and
// converting it back to []int shares too.

// ViewedSliceType is the host slice type T that td binds when a script
// slice converts to T as a view, nil otherwise: byte slices share their
// array instead.
func ViewedSliceType(td *runtime.TypeDef) reflect.Type {
	if td == nil || td.HostNew == nil {
		return nil
	}
	rt := runtime.HostType(td)
	if rt != nil && rt.Kind() == reflect.Pointer && rt.Name() == "" {
		rt = rt.Elem() // HostNew spells *T
	}
	if rt == nil || rt.Kind() != reflect.Slice || rt.Elem() == reflect.TypeFor[byte]() {
		return nil
	}
	switch k := rt.Elem().Kind(); {
	case basicClass(k) != 0, k == reflect.Struct, k == reflect.Pointer, k == reflect.Interface,
		k == reflect.Slice, k == reflect.Map:
		return rt
	}
	return nil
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
	c, err := scalarMarshal.copyView(s, rt, nil)
	if err != nil {
		return nil, false
	}
	return c.host.Interface(), true
}

// viewCopy is a host copy of a script slice for one host call. It covers
// the slice's capacity, so a callee that appends in place writes the spare
// elements a script reslice can reach, as it would in Go.
type viewCopy struct {
	owner *viewCopier
	full  *runtime.Slice // the script slice up to its capacity
	host  reflect.Value  // the copy, with the length and capacity of the slice
	pre   reflect.Value  // what host held before the call
	// elems are the script elements before the call; nil for basic ones,
	// which have no identity to keep.
	elems []runtime.Value
}

func (m *Marshal) copyView(s *runtime.Slice, rt reflect.Type, vc runtime.VMCaller) (*viewCopy, error) {
	c := &viewCopier{m: m, vc: vc}
	return c.slice(s, rt)
}

// writeBack stores what the callee changed, in the slice and in the
// containers among its elements, into the script values.
func (c *viewCopy) writeBack() {
	for _, inner := range c.owner.slices {
		inner.store()
	}
	for _, inner := range c.owner.maps {
		inner.store()
	}
}

// store writes the elements the callee changed into the script slice. An
// element it left alone keeps the script's value, which a callback may have
// rewritten meanwhile.
func (c *viewCopy) store() {
	host := c.host.Slice(0, c.host.Cap())
	var moved map[any]runtime.Value
	for i := range host.Len() {
		ev := host.Index(i)
		if sameHostValue(ev, c.pre.Index(i)) {
			continue
		}
		old := c.full.Elem(int64(i))
		switch {
		case ev.Kind() == reflect.Struct:
			// the slot keeps its box, so a pointer to the element sees
			// the new value
			if box := structBox(old, ev.Type()); box.IsValid() {
				box.Set(ev)
				// a slice over a host array has the value there as well
				c.full.SetElem(int64(i), old)
				continue
			}
			c.full.SetElem(int64(i), boxStructLike(old, ev))
		case c.elems != nil:
			// a sort or a swap moves elements: each takes its own script
			// value along
			if moved == nil {
				moved = c.byIdentity()
			}
			if e, ok := moved[hostIdentity(ev)]; ok {
				c.full.SetElem(int64(i), e)
				continue
			}
			c.full.SetElem(int64(i), c.owner.scriptElem(ev, c.full.Typ))
		default:
			c.full.SetElem(int64(i), retagElem(old, GoValueOf(ev)))
		}
	}
}

// byIdentity maps the identity of each host element to the script value it
// was copied from.
func (c *viewCopy) byIdentity() map[any]runtime.Value {
	m := make(map[any]runtime.Value, len(c.elems))
	for i, e := range c.elems {
		if id := hostIdentity(c.pre.Index(i)); id != nil && e != nil {
			m[id] = e
		}
	}
	return m
}

// reslice is the part of the script slice that the host slice rv, a part of
// the copy, stands for; ok is false when rv has another array.
func (c *viewCopy) reslice(rv reflect.Value) (s *runtime.Slice, ok bool) {
	size := rv.Type().Elem().Size()
	if rv.Type() != c.host.Type() || c.host.Cap() == 0 || size == 0 || rv.Pointer() < c.host.Pointer() {
		return nil, false
	}
	off, limit := int((rv.Pointer()-c.host.Pointer())/size), c.host.Cap()
	if off >= limit || off+rv.Cap() > limit {
		return nil, false
	}
	if rv.Cap() == 0 {
		off = limit // where s[cap:] points is unspecified
	}
	return c.full.Reslice(int64(off), int64(off+rv.Len()), int64(off+rv.Cap()), c.full.Typ, true), true
}

// viewCopier makes the copies of one host call. Script containers that
// share storage get host containers that share theirs, so the callee sees
// the same aliases: slices of one array become slices of one copy, and a
// map is copied once.
type viewCopier struct {
	m      *Marshal
	vc     runtime.VMCaller
	slices []*viewCopy
	maps   []*mapCopy
	byEnd  map[copyKey]*viewCopy
	byMap  map[*runtime.Map]*mapCopy
}

// copyKey names a script array by the address its slices' capacity ends at.
type copyKey struct {
	end uintptr
	rt  reflect.Type
}

const valueSize = unsafe.Sizeof(runtime.Value(nil))

// extent is the address range of the elements of s up to its capacity.
func extent(s *runtime.Slice) (start, end uintptr) {
	elems := s.Elems()
	start = reflect.ValueOf(elems).Pointer()
	return start, start + uintptr(cap(elems))*valueSize
}

// slice copies s as an rt, or reslices the copy of a slice around it.
func (c *viewCopier) slice(s *runtime.Slice, rt reflect.Type) (*viewCopy, error) {
	n, size := int(s.Len()), int(s.Cap())
	shared := !s.Virtual() && !s.CompactBytes() && size > 0
	var key copyKey
	if shared {
		start, end := extent(s)
		key = copyKey{end, rt}
		if outer := c.byEnd[key]; outer != nil {
			if from, _ := extent(outer.full); from <= start {
				off := int((start - from) / valueSize)
				return &viewCopy{owner: c, host: outer.host.Slice3(off, off+n, off+size)}, nil
			}
		}
	}
	cp := &viewCopy{
		owner: c,
		full:  s.Reslice(0, int64(size), int64(size), s.Typ, false),
		host:  reflect.MakeSlice(rt, size, size),
		pre:   reflect.MakeSlice(rt, size, size),
	}
	if shared {
		if c.byEnd == nil {
			c.byEnd = map[copyKey]*viewCopy{}
		}
		c.byEnd[key] = cp // before the elements, which may lead back here
	}
	c.slices = append(c.slices, cp)
	et := rt.Elem()
	widest := c.widest(cp.full, et)
	for i := range size {
		e := cp.full.Elem(int64(i))
		if e == nil {
			continue // spare capacity nothing wrote yet
		}
		if s, ok := runtime.Unwrap(e).(*runtime.Slice); ok && widest != nil {
			_, end := extent(s)
			if w := widest[end]; w != nil {
				if _, err := c.slice(w, et); err != nil {
					return nil, err
				}
			}
		}
		ev, err := c.elem(e, et)
		if err != nil {
			return nil, err
		}
		cp.host.Index(i).Set(ev)
	}
	reflect.Copy(cp.pre, cp.host)
	switch et.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Map:
		cp.elems = slices.Clone(cp.full.Elems())
	}
	cp.host = cp.host.Slice(0, n)
	return cp, nil
}

// widest lists, for the arrays that several elements of s are slices of,
// the element that starts first: its copy covers the others.
func (c *viewCopier) widest(s *runtime.Slice, et reflect.Type) map[uintptr]*runtime.Slice {
	if et.Kind() != reflect.Slice {
		return nil
	}
	m := map[uintptr]*runtime.Slice{}
	for _, e := range s.Elems() {
		inner, ok := runtime.Unwrap(e).(*runtime.Slice)
		if !ok || !copiedSlice(inner, et) || inner.Cap() == 0 {
			continue
		}
		start, end := extent(inner)
		if w := m[end]; w != nil {
			if from, _ := extent(w); from <= start {
				continue
			}
		}
		m[end] = inner
	}
	return m
}

// copiedSlice reports whether s crosses as an et by copy: bytes and a slice
// that has a host array share it.
func copiedSlice(s *runtime.Slice, et reflect.Type) bool {
	return !s.Virtual() && !s.CompactBytes() && !hostBacked(s, et)
}

func hostBacked(s *runtime.Slice, et reflect.Type) bool {
	return s.Host.IsValid() && s.Host.Kind() == reflect.Slice && s.Host.Type().ConvertibleTo(et) && int64(s.Host.Len()) == s.Len()
}

// elem is the host value of type et for the script value e.
func (c *viewCopier) elem(e runtime.Value, et reflect.Type) (reflect.Value, error) {
	switch x := runtime.Unwrap(e).(type) {
	case *runtime.Slice:
		if et.Kind() != reflect.Slice {
			break
		}
		if gv, ok := ShareByteSlice(x, et); ok {
			return reflect.ValueOf(gv.V), nil
		}
		if hostBacked(x, et) {
			return x.Host.Convert(et), nil
		}
		if copiedSlice(x, et) {
			cp, err := c.slice(x, et)
			if err != nil {
				return reflect.Value{}, err
			}
			return cp.host, nil
		}
	case *runtime.Map:
		if et.Kind() == reflect.Map {
			return c.mapValue(x, et)
		}
	}
	return c.m.ToReflect(e, et, c.vc)
}

// scriptElem is the script value for the host value ev that the callee
// stored into a container of type td: a part of an array the script shares
// stays a slice of it.
func (c *viewCopier) scriptElem(ev reflect.Value, td *runtime.TypeDef) runtime.Value {
	if ev.Kind() != reflect.Slice && ev.Kind() != reflect.Map {
		return GoSlotValueOf(ev)
	}
	var et *runtime.TypeDef
	if td != nil && c.vc != nil {
		et, _ = c.vc.ElemOf(td)
	}
	if ev.IsNil() {
		if et != nil {
			return &runtime.TypedNil{Typ: et}
		}
		return GoSlotValueOf(ev)
	}
	if ev.Kind() == reflect.Map {
		for _, mc := range c.maps {
			if mc.host.Type() == ev.Type() && mc.host.Pointer() == ev.Pointer() {
				return mc.script
			}
		}
		return GoSlotValueOf(ev)
	}
	for _, cp := range c.slices {
		if s, ok := cp.reslice(ev); ok {
			return s
		}
	}
	v := GoSlotValueOf(ev)
	if ev.Type().Elem() == reflect.TypeFor[byte]() && ev.Type().Name() == "" {
		v = runtime.NewByteSlice(ev.Bytes(), nil)
	}
	if s, ok := v.(*runtime.Slice); ok && et != nil {
		return runtime.ReheaderSlice(s, et)
	}
	return v
}

// mapCopy is the host copy of a script map for one host call.
type mapCopy struct {
	owner     *viewCopier
	script    *runtime.Map
	host, pre reflect.Value
	keys      map[any]runtime.Value // the script key of each host key
}

func (c *viewCopier) mapValue(x *runtime.Map, rt reflect.Type) (reflect.Value, error) {
	if mc := c.byMap[x.Header()]; mc != nil && mc.host.Type() == rt {
		return mc.host, nil
	}
	mc := &mapCopy{
		owner:  c,
		script: x,
		host:   reflect.MakeMapWithSize(rt, x.Len()),
		pre:    reflect.MakeMapWithSize(rt, x.Len()),
		keys:   make(map[any]runtime.Value, x.Len()),
	}
	if c.byMap == nil {
		c.byMap = map[*runtime.Map]*mapCopy{}
	}
	c.byMap[x.Header()] = mc // before the values, which may lead back here
	c.maps = append(c.maps, mc)
	for i := range x.Len() {
		k, e := x.At(i)
		kv, err := c.m.ToReflect(k, rt.Key(), c.vc)
		if err != nil {
			return reflect.Value{}, err
		}
		ev, err := c.elem(e, rt.Elem())
		if err != nil {
			return reflect.Value{}, err
		}
		mc.host.SetMapIndex(kv, ev)
		mc.pre.SetMapIndex(kv, ev)
		mc.keys[kv.Interface()] = k
	}
	return mc.host, nil
}

// store applies the entries the callee added, replaced or deleted.
func (c *mapCopy) store() {
	for it := c.host.MapRange(); it.Next(); {
		k, ev := it.Key(), it.Value()
		if !k.Equal(k) {
			continue // a NaN key finds no entry, in either map
		}
		if old := c.pre.MapIndex(k); old.IsValid() && sameHostValue(ev, old) {
			continue
		}
		sk, ok := c.keys[k.Interface()]
		if !ok {
			sk = goSlotKeyValueOf(k)
		}
		v := c.owner.scriptElem(ev, c.script.Typ)
		if old, ok := c.script.Get(sk); ok {
			v = retagElem(old, v)
		}
		c.script.Insert(sk, v)
	}
	for it := c.pre.MapRange(); it.Next(); {
		if !c.host.MapIndex(it.Key()).IsValid() {
			c.script.Delete(c.keys[it.Key().Interface()])
		}
	}
}

// hostIdentity is a map key equal for two host pointers or interface values
// that are the same value; nil when rv has none (a nil, an empty slice, or a
// dynamic type that neither compares nor is a reference).
func hostIdentity(rv reflect.Value) any {
	if rv.IsNil() {
		return nil
	}
	if rv.Comparable() {
		return rv.Interface()
	}
	e := rv
	if rv.Kind() == reflect.Interface {
		e = rv.Elem()
	}
	switch e.Kind() {
	case reflect.Slice:
		if e.Cap() == 0 {
			return nil // all empty arrays may share one address
		}
		return headerKey{e.Type(), e.Pointer(), e.Len(), e.Cap()}
	case reflect.Map, reflect.Func:
		return headerKey{typ: e.Type(), ptr: e.Pointer()}
	}
	return nil
}

// headerKey identifies a slice, map or func by what an assignment copies.
type headerKey struct {
	typ      reflect.Type
	ptr      uintptr
	len, cap int
}

// structBox is the host struct of type rt a script element holds boxed as
// *rt, or an invalid value.
func structBox(x runtime.Value, rt reflect.Type) reflect.Value {
	gv, ok := runtime.Unwrap(x).(*runtime.GoValue)
	if !ok {
		return reflect.Value{}
	}
	if rv := reflect.ValueOf(gv.V); rv.Kind() == reflect.Pointer && !rv.IsNil() && rv.Type().Elem() == rt {
		return rv.Elem()
	}
	return reflect.Value{}
}

// boxStructLike boxes the host struct ev the way a script variable of its
// type holds one, under the tag of the element old it replaces.
func boxStructLike(old runtime.Value, ev reflect.Value) runtime.Value {
	p := reflect.New(ev.Type())
	p.Elem().Set(ev)
	box := &runtime.GoValue{V: p.Interface()}
	if n, ok := old.(*runtime.Named); ok && n.Typ != nil {
		return runtime.Tag(n.Typ, box)
	}
	return box
}

// sameHostValue reports whether b still is the value a, comparing what an
// assignment copies: a slice, map or func field by its header.
func sameHostValue(a, b reflect.Value) bool {
	switch a.Kind() {
	case reflect.Struct:
		for i := range a.NumField() {
			if !sameHostValue(a.Field(i), b.Field(i)) {
				return false
			}
		}
		return true
	case reflect.Array:
		for i := range a.Len() {
			if !sameHostValue(a.Index(i), b.Index(i)) {
				return false
			}
		}
		return true
	case reflect.Interface:
		if a.IsNil() || b.IsNil() {
			return a.IsNil() && b.IsNil()
		}
		a, b = a.Elem(), b.Elem()
		return a.Type() == b.Type() && sameHostValue(a, b)
	case reflect.Slice:
		return a.Pointer() == b.Pointer() && a.Len() == b.Len() && a.Cap() == b.Cap()
	case reflect.Map, reflect.Func:
		return a.Pointer() == b.Pointer()
	}
	return a.Equal(b)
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
// the script slice no longer shares. An element the host type cannot hold
// panics: the method must not run on a slice that misses elements.
func (m *Marshal) LoadView(vc runtime.VMCaller, n *runtime.Named, dst reflect.Value) (store func(reflect.Value) (*runtime.Slice, bool), ok bool) {
	s, rt, ok := SliceViewOf(n)
	if !ok || dst.Type() != rt {
		return nil, false
	}
	c, err := m.copyView(s, rt, vc)
	if err != nil {
		panic(&runtime.Panic{Value: &runtime.GoValue{V: err}})
	}
	dst.Set(c.host)
	return func(rv reflect.Value) (*runtime.Slice, bool) {
		c.writeBack()
		if rv.IsNil() {
			return nil, false
		}
		if rv.Pointer() == c.host.Pointer() && rv.Cap() == c.host.Cap() {
			return s.Reslice(0, int64(rv.Len()), 0, s.Typ, false), true
		}
		return c.reslice(rv)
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
