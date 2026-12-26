// sliceview.go is the script-side view of a host slice type whose
// elements are not bytes: sort.IntSlice(xs) over a script []int.
package hostbridge

import (
	"cmp"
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
// the package sort and slices of slices or maps are the exception (see
// bornView): a script-made value is a view from the start, so converting it
// back to []int shares too.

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
// rt as views: the types whose methods [sortMethod] runs without a copy, and
// slices of containers, whose elements a boxed host slice could not share
// with script code.
func bornView(rt reflect.Type) bool {
	if isContainer(rt.Elem()) {
		return true
	}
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
		if ev := full.Index(i); isContainer(ev.Type()) && ev.IsNil() {
			elems[i] = nilContainer(ev.Type())
		} else {
			elems[i] = GoValueOf(ev)
		}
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

// viewCopier copies the script containers one host call can reach and
// writes back what the call changed. Script containers that share storage
// get host containers that share theirs, so the callee sees the same
// aliases: each script array and each map is copied once.
//
// A copy covers a slice's capacity, so a callee that appends in place
// writes the spare elements a script reslice can reach, as it would in Go.
type viewCopier struct {
	m  *Marshal
	vc runtime.VMCaller
	// script are the script arrays, by host element type.
	script arraySet
	// fresh are the host arrays the callee stored into a script container.
	fresh arraySet
	// hosts are the host arrays of the copies.
	hosts arraySet
	maps  map[any]*mapCopy
	// mapOrder lists maps in the order they were copied.
	mapOrder []*mapCopy
}

// array is a range of memory that one slice, or several overlapping ones,
// cover up to their capacity.
type array struct {
	start, end uintptr
	ptr        unsafe.Pointer // start
	slice      *runtime.Slice // a script slice that starts there
	copy       *arrayCopy     // set once copied
	made       *runtime.Slice // the script slice made for a fresh host array
}

// arraySet holds arrays by element type; after join they are disjoint and
// in order.
type arraySet struct {
	byType map[reflect.Type][]*array
	seen   map[arrayKey]bool
}

type arrayKey struct {
	et         reflect.Type
	start, end uintptr
}

// add records an array and reports whether it is new.
func (s *arraySet) add(et reflect.Type, a *array) bool {
	key := arrayKey{et, a.start, a.end}
	if s.seen[key] {
		return false
	}
	if s.seen == nil {
		s.byType, s.seen = map[reflect.Type][]*array{}, map[arrayKey]bool{}
	}
	s.seen[key] = true
	s.byType[et] = append(s.byType[et], a)
	return true
}

func (s *arraySet) join() {
	for et, all := range s.byType {
		slices.SortStableFunc(all, func(a, b *array) int {
			return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(b.end, a.end))
		})
		joined := all[:1]
		for _, a := range all[1:] {
			if last := joined[len(joined)-1]; a.start < last.end {
				last.end = max(last.end, a.end)
			} else {
				joined = append(joined, a)
			}
		}
		s.byType[et] = joined
	}
}

// at is the array that holds the address p.
func (s *arraySet) at(et reflect.Type, p uintptr) *array {
	all := s.byType[et]
	i, ok := slices.BinarySearchFunc(all, p, func(a *array, p uintptr) int { return cmp.Compare(a.start, p) })
	if !ok {
		i--
	}
	if i < 0 || p >= all[i].end {
		return nil
	}
	return all[i]
}

const valueSize = unsafe.Sizeof(runtime.Value(nil))

// scriptArray is the array of s, nil when s does not keep one Value per
// element or has none.
func scriptArray(s *runtime.Slice) *array {
	if s.Virtual() || s.CompactBytes() || s.Cap() == 0 {
		return nil
	}
	p := unsafe.Pointer(unsafe.SliceData(s.Elems()))
	return &array{start: uintptr(p), end: uintptr(p) + uintptr(s.Cap())*valueSize, ptr: p, slice: s}
}

func isContainer(rt reflect.Type) bool {
	return rt.Kind() == reflect.Slice || rt.Kind() == reflect.Map
}

// arrayCopy is the host copy of a script array.
type arrayCopy struct {
	full *runtime.Slice // the whole script array
	host reflect.Value  // its copy, of the unnamed slice type
	pre  reflect.Value  // what host held before the call
	// elems are the script elements before the call; nil for basic ones,
	// which have no identity to keep.
	elems []runtime.Value
}

// viewCopy is what a host call gets for a view.
type viewCopy struct {
	owner *viewCopier
	array *arrayCopy
	host  reflect.Value // a slice of the array's copy, as long as the view
}

func (m *Marshal) copyView(s *runtime.Slice, rt reflect.Type, vc runtime.VMCaller) (*viewCopy, error) {
	c := &viewCopier{m: m, vc: vc, maps: map[any]*mapCopy{}}
	c.find(s, rt, map[any]bool{})
	c.script.join()
	return c.slice(s, rt)
}

// find records the script arrays reachable from x, a value of type rt.
func (c *viewCopier) find(x runtime.Value, rt reflect.Type, seen map[any]bool) {
	switch x := runtime.Unwrap(x).(type) {
	case *runtime.Slice:
		if rt.Kind() != reflect.Slice {
			return
		}
		a := scriptArray(x)
		if a == nil || !c.script.add(rt.Elem(), a) || !isContainer(rt.Elem()) {
			return
		}
		for _, e := range x.Elems()[:x.Cap()] {
			c.find(e, rt.Elem(), seen)
		}
	case *runtime.Map:
		if rt.Kind() != reflect.Map || !isContainer(rt.Elem()) || seen[x.Identity()] {
			return
		}
		seen[x.Identity()] = true
		for i := range x.Len() {
			_, e := x.At(i)
			c.find(e, rt.Elem(), seen)
		}
	}
}

// slice copies the script slice s as an rt.
func (c *viewCopier) slice(s *runtime.Slice, rt reflect.Type) (*viewCopy, error) {
	n, size := int(s.Len()), int(s.Cap())
	at := scriptArray(s)
	if at == nil {
		cp, err := c.array(s.Reslice(0, int64(size), int64(size), s.Typ, false), rt.Elem(), nil)
		if err != nil {
			return nil, err
		}
		return &viewCopy{owner: c, array: cp, host: cp.host.Slice(0, n).Convert(rt)}, nil
	}
	a := c.script.at(rt.Elem(), at.start)
	if a.copy == nil {
		total := int64((a.end - a.start) / valueSize)
		full := a.slice
		if full.Cap() == total {
			full = full.Reslice(0, total, total, full.Typ, false)
		} else {
			// overlapping slices of one array, none of which covers it
			full = runtime.NewSlice(unsafe.Slice((*runtime.Value)(a.ptr), total), full.Typ)
		}
		if _, err := c.array(full, rt.Elem(), a); err != nil {
			return nil, err
		}
	}
	off := int((at.start - a.start) / valueSize)
	return &viewCopy{owner: c, array: a.copy, host: a.copy.host.Slice3(off, off+n, off+size).Convert(rt)}, nil
}

// array copies every element of full. The copy is set on a, if any, before
// the elements, which may lead back to it.
func (c *viewCopier) array(full *runtime.Slice, et reflect.Type, a *array) (*arrayCopy, error) {
	size := int(full.Len())
	st := reflect.SliceOf(et)
	cp := &arrayCopy{full: full, host: reflect.MakeSlice(st, size, size), pre: reflect.MakeSlice(st, size, size)}
	if a != nil {
		a.copy = cp
	}
	for i := range size {
		e := full.Elem(int64(i))
		if e == nil {
			continue // spare capacity nothing wrote yet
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
		cp.elems = slices.Clone(full.Elems())
	}
	return cp, nil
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
		cp, err := c.slice(x, et)
		if err != nil {
			return reflect.Value{}, err
		}
		return cp.host, nil
	case *runtime.Map:
		if et.Kind() == reflect.Map {
			return c.mapValue(x, et)
		}
	}
	return c.m.ToReflect(e, et, c.vc)
}

// mapCopy is the host copy of a script map for one host call.
type mapCopy struct {
	script    *runtime.Map
	host, pre reflect.Value
	keys      map[any]runtime.Value // the script key of each host key
}

// mapKey names the copy of a script map as a host type.
type mapKey struct {
	id any
	rt reflect.Type
}

func (c *viewCopier) mapValue(x *runtime.Map, rt reflect.Type) (reflect.Value, error) {
	mt := reflect.MapOf(rt.Key(), rt.Elem())
	key := mapKey{x.Identity(), mt}
	if mc := c.maps[key]; mc != nil {
		return mc.host.Convert(rt), nil
	}
	mc := &mapCopy{
		script: x,
		host:   reflect.MakeMapWithSize(mt, x.Len()),
		pre:    reflect.MakeMapWithSize(mt, x.Len()),
		keys:   make(map[any]runtime.Value, x.Len()),
	}
	c.maps[key] = mc // before the values, which may lead back here
	c.mapOrder = append(c.mapOrder, mc)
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
	return mc.host.Convert(rt), nil
}

// changed calls fn for the elements the callee changed.
func (c *arrayCopy) changed(fn func(i int, ev reflect.Value)) {
	for i := range c.host.Len() {
		if ev := c.host.Index(i); !sameHostValue(ev, c.pre.Index(i)) {
			fn(i, ev)
		}
	}
}

// changed calls fn for the entries the callee added or replaced.
func (c *mapCopy) changed(fn func(k, ev reflect.Value)) {
	for it := c.host.MapRange(); it.Next(); {
		k, ev := it.Key(), it.Value()
		if !k.Equal(k) {
			continue // a NaN key finds no entry, in either map
		}
		if old := c.pre.MapIndex(k); !old.IsValid() || !sameHostValue(ev, old) {
			fn(k, ev)
		}
	}
}

// writeBack stores what the callee changed, in the slice and in the
// containers among its elements, into the script values.
func (v *viewCopy) writeBack() {
	c := v.owner
	copies := []*arrayCopy{v.array}
	for _, all := range c.script.byType {
		for _, a := range all {
			if a.copy != nil && a.copy != v.array {
				copies = append(copies, a.copy)
			}
		}
	}
	for _, cp := range copies {
		et, p := cp.host.Type().Elem(), cp.host.Pointer()
		if end := p + uintptr(cp.host.Len())*et.Size(); end > p {
			c.hosts.add(et, &array{start: p, end: end, copy: cp})
		}
	}
	c.hosts.join()
	c.fresh = arraySet{} // a view stored twice looks again
	for _, cp := range copies {
		if isContainer(cp.host.Type().Elem()) {
			cp.changed(func(_ int, ev reflect.Value) { c.findFresh(ev) })
		}
	}
	for _, mc := range c.mapOrder {
		if isContainer(mc.host.Type().Elem()) {
			mc.changed(func(_, ev reflect.Value) { c.findFresh(ev) })
		}
	}
	c.fresh.join()
	for _, cp := range copies {
		c.storeArray(cp)
	}
	for _, mc := range c.mapOrder {
		c.storeMap(mc)
	}
}

// storeArray writes the elements the callee changed into the script array.
// An element it left alone keeps the script's value, which a callback may
// have rewritten meanwhile.
func (c *viewCopier) storeArray(cp *arrayCopy) {
	var moved map[any]runtime.Value
	cp.changed(func(i int, ev reflect.Value) {
		old := cp.full.Elem(int64(i))
		switch {
		case ev.Kind() == reflect.Struct:
			// the slot keeps its box, so a pointer to the element sees
			// the new value
			if box := structBox(old, ev.Type()); box.IsValid() {
				box.Set(ev)
				// a slice over a host array has the value there as well
				cp.full.SetElem(int64(i), old)
				return
			}
			cp.full.SetElem(int64(i), boxStructLike(old, ev))
		case cp.elems != nil:
			// a sort or a swap moves elements: each takes its own script
			// value along
			if moved == nil {
				moved = cp.byIdentity()
			}
			e, ok := moved[hostIdentity(ev)]
			if !ok {
				e = c.scriptElem(ev, cp.full.Typ)
			}
			cp.full.SetElem(int64(i), e)
		default:
			cp.full.SetElem(int64(i), retagElem(old, GoValueOf(ev)))
		}
	})
}

// storeMap applies the entries the callee added, replaced or deleted.
func (c *viewCopier) storeMap(mc *mapCopy) {
	mc.changed(func(k, ev reflect.Value) {
		sk, ok := mc.keys[k.Interface()]
		if !ok {
			sk = goSlotKeyValueOf(k)
		}
		v := c.scriptElem(ev, mc.script.Typ)
		if old, ok := mc.script.Get(sk); ok {
			v = retagElem(old, v)
		}
		mc.script.Insert(sk, v)
	})
	for it := mc.pre.MapRange(); it.Next(); {
		if !mc.host.MapIndex(it.Key()).IsValid() {
			mc.script.Delete(mc.keys[it.Key().Interface()])
		}
	}
}

// byIdentity maps the identity of each host element to the script value it
// was copied from.
func (c *arrayCopy) byIdentity() map[any]runtime.Value {
	m := make(map[any]runtime.Value, len(c.elems))
	for i, e := range c.elems {
		if id := hostIdentity(c.pre.Index(i)); id != nil && e != nil {
			m[id] = e
		}
	}
	return m
}

// reslice is the part of the script array that the host slice rv, a part of
// the copy, stands for; ok is false when rv has another array.
func (c *arrayCopy) reslice(rv reflect.Value) (s *runtime.Slice, ok bool) {
	size := rv.Type().Elem().Size()
	if rv.Type().Elem() != c.host.Type().Elem() || c.host.Len() == 0 || size == 0 || rv.Pointer() < c.host.Pointer() {
		return nil, false
	}
	off, limit := int((rv.Pointer()-c.host.Pointer())/size), c.host.Len()
	if off >= limit || off+rv.Cap() > limit {
		return nil, false
	}
	return c.full.Reslice(int64(off), int64(off+rv.Len()), int64(off+rv.Cap()), c.full.Typ, true), true
}

// known is the script slice for a host slice of a copied array.
func (c *viewCopier) known(rv reflect.Value) (*runtime.Slice, bool) {
	a := c.hosts.at(rv.Type().Elem(), rv.Pointer())
	if a == nil {
		return nil, false
	}
	return a.copy.reslice(rv)
}

// becomesScript reports whether the host slice rv turns into a script slice
// with elements of its own: bytes are shared, and a named type keeps its
// box.
func becomesScript(rv reflect.Value) bool {
	return rv.Type().Name() == "" && rv.Type().Elem() != reflect.TypeFor[byte]() &&
		rv.Cap() > 0 && rv.Type().Elem().Size() > 0
}

// findFresh records the host arrays ev, a value the callee stored, brings.
func (c *viewCopier) findFresh(ev reflect.Value) {
	if ev.Kind() != reflect.Slice || !becomesScript(ev) {
		return
	}
	if _, ok := c.known(ev); ok {
		return
	}
	et := ev.Type().Elem()
	a := &array{start: ev.Pointer(), end: ev.Pointer() + uintptr(ev.Cap())*et.Size(), ptr: ev.UnsafePointer()}
	if !c.fresh.add(et, a) || !isContainer(et) {
		return
	}
	for i := range ev.Cap() {
		c.findFresh(ev.Slice(0, ev.Cap()).Index(i))
	}
}

// scriptElem is the script value for the host value ev that the callee
// stored into a container of type td: a part of an array the script shares
// stays a slice of it, and slices of a new array share one script array.
func (c *viewCopier) scriptElem(ev reflect.Value, td *runtime.TypeDef) runtime.Value {
	if !isContainer(ev.Type()) {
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
		return nilContainer(ev.Type())
	}
	named := ev.Type().Name() != ""
	if ev.Kind() == reflect.Map {
		for _, mc := range c.mapOrder {
			if mc.host.Pointer() == ev.Pointer() {
				if named && et != nil {
					return runtime.Tag(et, mc.script)
				}
				return mc.script
			}
		}
		return GoSlotValueOf(ev)
	}
	if s, ok := c.known(ev); ok {
		if named && et != nil {
			return runtime.Tag(et, s)
		}
		return s
	}
	if !named && ev.Type().Elem() == reflect.TypeFor[byte]() {
		return runtime.NewByteSlice(ev.Bytes(), cmp.Or(et, HostSliceTypOf(ev.Type().Elem())))
	}
	if !becomesScript(ev) {
		return GoSlotValueOf(ev)
	}
	return c.freshSlice(ev, cmp.Or(et, HostSliceTypOf(ev.Type().Elem())))
}

// freshSlice is the script slice of type td for the host slice ev, which
// findFresh saw. It does not keep the host array: later calls copy it like
// any other script slice.
func (c *viewCopier) freshSlice(ev reflect.Value, td *runtime.TypeDef) runtime.Value {
	et := ev.Type().Elem()
	a := c.fresh.at(et, ev.Pointer())
	if a.made == nil {
		host := reflect.SliceAt(et, a.ptr, int((a.end-a.start)/et.Size()))
		elems := make([]runtime.Value, host.Len())
		a.made = runtime.NewSlice(elems, td) // before the elements, which may lead back here
		for i := range elems {
			if isContainer(et) {
				elems[i] = c.scriptElem(host.Index(i), td)
			} else {
				elems[i] = GoValueOf(host.Index(i))
			}
		}
	}
	off := int64((ev.Pointer() - a.start) / et.Size())
	return a.made.Reslice(off, off+int64(ev.Len()), off+int64(ev.Cap()), td, true)
}

// nilContainer is the nil of the host slice or map type rt.
func nilContainer(rt reflect.Type) runtime.Value {
	if rt.Kind() == reflect.Map && rt.Name() == "" {
		return &runtime.TypedNil{Typ: HostMapTypOf(rt)}
	}
	return GoValueOf(reflect.Zero(rt))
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
		return c.array.reslice(rv)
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
	default:
		return nil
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
