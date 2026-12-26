// hostslice.go operates on host-named slices (net.IP and friends)
// behind their box: unboxing to script slices, storing/reboxing the
// results, append/copy on the host backing, host slice conversion and
// composite literals.
package hostbridge

import (
	"fmt"
	"reflect"

	"github.com/podhmo/minigo/internal/runtime"
)

// A boxed host named slice (a net.IP handed in by the embedder or returned
// by a host call) keeps its box for method dispatch. The builtins and
// intrinsics that only know script slices reach it through the functions
// below: read it as a script slice (UnboxHostSlice), write the result of
// an in-place operation back (StoreHostSlice), and give a slice result of
// the same type its host type again (ReboxHostSlice). append and copy
// operate on the host backing directly.

// HostSliceOf reports whether x — a bare box, a variable cell holding
// one, or a Named tag over either — carries a host slice, and returns the
// box and the slice itself.
func HostSliceOf(x runtime.Value) (*runtime.GoValue, reflect.Value, bool) {
	if c, ok := x.(*runtime.Cell); ok {
		x = c.Value()
	}
	if n, ok := x.(*runtime.Named); ok {
		x = n.V
	}
	gv, ok := x.(*runtime.GoValue)
	if !ok {
		return nil, reflect.Value{}, false
	}
	rv := reflect.ValueOf(gv.V)
	if rv.Kind() != reflect.Slice {
		return nil, reflect.Value{}, false
	}
	return gv, rv, true
}

// UnboxHostSlice reads a boxed host slice as the script slice of the same
// shape (an unnamed []E, as for any host slice that is not named): a
// snapshot — element writes into it do not reach the host. A nil host
// slice reads as a typed nil. ok is false when x holds no host slice.
func UnboxHostSlice(x runtime.Value) (runtime.Value, bool) {
	_, rv, ok := HostSliceOf(x)
	if !ok {
		return nil, false
	}
	if rv.Type().Name() != "" {
		rv = rv.Convert(reflect.SliceOf(rv.Type().Elem()))
	}
	return GoValueOf(rv), true
}

// hostSliceLike boxes hv, a host slice derived from host, the way host was
// boxed: a Named tag stays on the result.
func hostSliceLike(host runtime.Value, hv reflect.Value) runtime.Value {
	if c, ok := host.(*runtime.Cell); ok {
		host = c.Value()
	}
	box := &runtime.GoValue{V: hv.Interface()}
	if n, ok := host.(*runtime.Named); ok {
		return runtime.Tag(n.Typ, box)
	}
	return box
}

// StoreHostSlice writes the elements of snap — a snapshot UnboxHostSlice
// returned for host that an in-place operation reordered — back into the
// host slice's own backing.
func (m *Marshal) StoreHostSlice(vc runtime.VMCaller, host, snap runtime.Value) error {
	_, rv, ok := HostSliceOf(host)
	s, isSlice := snap.(*runtime.Slice)
	if !ok || !isSlice {
		return nil
	}
	et := rv.Type().Elem()
	for i := 0; i < int(s.Len()) && i < rv.Len(); i++ {
		ev, err := m.ToReflect(s.Elem(int64(i)), et, vc)
		if err != nil {
			return err
		}
		rv.Index(i).Set(ev)
	}
	return nil
}

// ReboxHostSlice gives res, a slice result an intrinsic computed from
// snap (the snapshot of host), the host slice type again when it is a
// slice of the snapshot's own type: slices.Clone(ip) is a net.IP. A result
// that shares the snapshot's backing (slices.Compact, Delete) views the
// host backing the same way, so later writes reach it; any other result
// is a fresh host slice. Everything else passes through.
func (m *Marshal) ReboxHostSlice(vc runtime.VMCaller, host, snap, res runtime.Value) runtime.Value {
	_, rv, ok := HostSliceOf(host)
	sn, snOK := snap.(*runtime.Slice)
	rs, resOK := res.(*runtime.Slice)
	if !ok || !snOK || !resOK || rs.Typ != sn.Typ || rs.Virtual() {
		return res
	}
	if rb, rok := rs.Bytes(); rok && len(rb) > 0 {
		if sb, sok := sn.Bytes(); sok {
			for off := range sb {
				if &sb[off] == &rb[0] && off+len(rb) <= rv.Len() {
					return hostSliceLike(host, rv.Slice(off, off+len(rb)))
				}
			}
		}
	} else if len(rs.Elems()) > 0 {
		for off := range sn.Elems() {
			if &sn.Elems()[off] == &rs.Elems()[0] && off+len(rs.Elems()) <= rv.Len() {
				return hostSliceLike(host, rv.Slice(off, off+len(rs.Elems())))
			}
		}
	}
	hv, err := m.ToReflect(rs, rv.Type(), vc)
	if err != nil {
		return res
	}
	return hostSliceLike(host, hv.Convert(rv.Type()))
}

// AppendHostSlice is append(host, add...) on a boxed host slice: it grows
// the host slice itself, so an append within capacity writes the shared
// backing as in Go, and the result keeps the host type.
func (m *Marshal) AppendHostSlice(vc runtime.VMCaller, host runtime.Value, add []runtime.Value) (runtime.Value, error) {
	_, rv, ok := HostSliceOf(host)
	if !ok {
		return nil, fmt.Errorf("append on %T", host)
	}
	et := rv.Type().Elem()
	vals := make([]reflect.Value, len(add))
	for i, a := range add {
		ev, err := m.ToReflect(a, et, vc)
		if err != nil {
			return nil, fmt.Errorf("cannot use %T as %s value in append: %w", a, et, err)
		}
		vals[i] = ev
	}
	return hostSliceLike(host, reflect.Append(rv, vals...)), nil
}

// CopyIntoHostSlice is copy(host, src) with src already read as elements:
// it writes the host backing and reports how many elements it copied.
func (m *Marshal) CopyIntoHostSlice(vc runtime.VMCaller, host runtime.Value, src []runtime.Value) (int, error) {
	_, rv, ok := HostSliceOf(host)
	if !ok {
		return 0, fmt.Errorf("copy on %T", host)
	}
	n := min(rv.Len(), len(src))
	et := rv.Type().Elem()
	vals := make([]reflect.Value, n)
	for i := range vals {
		ev, err := m.ToReflect(src[i], et, vc)
		if err != nil {
			return 0, fmt.Errorf("cannot use %T as %s value in copy: %w", src[i], et, err)
		}
		vals[i] = ev
	}
	for i, ev := range vals {
		rv.Index(i).Set(ev)
	}
	return n, nil
}

// ShareByteSlice views the script []byte s as the host slice type rt
// (net.IP, json.RawMessage) over the same backing array, length and
// capacity. ok is false when s does not keep its elements as bytes or rt
// is no byte slice: only a copy could cross then.
func ShareByteSlice(s *runtime.Slice, rt reflect.Type) (*runtime.GoValue, bool) {
	bs, ok := s.Bytes()
	if !ok || rt.Kind() != reflect.Slice || !reflect.TypeFor[[]byte]().ConvertibleTo(rt) {
		return nil, false
	}
	return &runtime.GoValue{V: reflect.ValueOf(bs).Convert(rt).Interface()}, true
}

// hostSliceConv converts x to the host slice type of td (a bound named
// slice such as net.IP): from a host slice of a convertible type, a script
// slice, or — for a byte slice type — a string. Conversions between host
// slice types share the backing as in Go, and so does a script []byte. A
// script slice of another basic element type shares its elements as a view
// (see [ViewedSliceType]); any other one, or a string, is copied. ok is
// false when td is no host slice type or x has no such source.
func (m *Marshal) HostSliceConv(vc runtime.VMCaller, td *runtime.TypeDef, x runtime.Value) (runtime.Value, bool, error) {
	if td.HostNew == nil {
		return nil, false, nil
	}
	rt := runtime.HostType(td)
	if rt == nil {
		return nil, false, nil
	}
	// a bound type may box its *T (HostNew returns &T{}): the slice type
	// is the pointee, and a conversion produces the VALUE box —
	// HostSliceOf reads a slice box through len/index where a pointer
	// box would stay opaque.
	rtp := rt
	if rt.Kind() == reflect.Pointer {
		rt = rt.Elem()
	}
	if rt.Kind() != reflect.Slice {
		return nil, false, nil
	}
	if _, rv, ok := HostSliceOf(x); ok {
		if rv.Type() == rtp || rv.Type() == rt {
			return x, true, nil
		}
		if !rv.Type().ConvertibleTo(rt) {
			return nil, false, nil
		}
		return runtime.Tag(td, &runtime.GoValue{V: rv.Convert(rt).Interface()}), true, nil
	}
	switch s := x.(type) {
	case *runtime.Slice:
		if gv, ok := ShareByteSlice(s, rt); ok {
			return runtime.Tag(td, gv), true, nil
		}
		if ViewedSliceType(td) != nil {
			if err := m.checkElems(vc, s, rt.Elem()); err != nil {
				return nil, true, err
			}
			return runtime.Tag(td, s), true, nil
		}
		// a script slice that still carries its host backing (a
		// projected buf.Bytes()) shares it like a host-to-host
		// conversion — writes through either alias reach the same
		// array, as Go's []byte -> T conversion does.
		if s.Host.IsValid() && s.Host.Type().ConvertibleTo(rt) {
			return runtime.Tag(td, &runtime.GoValue{V: s.Host.Convert(rt).Interface()}), true, nil
		}
		hv, err := m.ToReflect(s, rt, vc)
		if err != nil {
			return nil, true, err
		}
		// an unnamed []E is assignable as it is; the conversion names it
		return runtime.Tag(td, &runtime.GoValue{V: hv.Convert(rt).Interface()}), true, nil
	case string:
		if rt.Elem().Kind() == reflect.Uint8 {
			return runtime.Tag(td, &runtime.GoValue{V: reflect.ValueOf([]byte(s)).Convert(rt).Interface()}), true, nil
		}
	}
	return nil, false, nil
}

// checkElems reports an element of s that does not convert to the host
// type et. A slice whose declared element type already is et needs no walk.
func (m *Marshal) checkElems(vc runtime.VMCaller, s *runtime.Slice, et reflect.Type) error {
	if shape := m.cachedHostShape(vc, s.Typ); shape != nil && shape.Kind() == reflect.Slice && shape.Elem() == et {
		return nil
	}
	for _, e := range s.Elems() {
		if _, err := m.ToReflect(e, et, vc); err != nil {
			return err
		}
	}
	return nil
}

// hostSliceLiteral builds the literal td{...} of a host slice type
// (`net.IP{1, 2, 3, 4}`): positional elements, or `index: element` pairs
// when kv, converted to the element type.
func (m *Marshal) HostSliceLiteral(h *IndexHooks, td *runtime.TypeDef, rt reflect.Type, n int, kv bool, raw []runtime.Value) runtime.Value {
	et := rt.Elem()
	type slot struct {
		idx int
		val reflect.Value
		raw runtime.Value
	}
	slots := make([]slot, 0, n)
	next, size := 0, 0
	for i := 0; i < n; i++ {
		e := raw[i]
		if kv {
			e = raw[2*i+1]
			if _, implicit := raw[2*i].(*runtime.ImplicitIndex); !implicit {
				idx, ok := IndexSmallInt(runtime.Unwrap(h.Materialize(raw[2*i])))
				if !ok || idx < 0 {
					h.Trap("%s literal index is %T", td.Name, raw[2*i])
				}
				next = int(idx)
			}
		}
		ev, err := m.ToReflect(e, et, h.VC)
		if err != nil {
			h.Trap("cannot use %T as %s value in %s literal: %v", e, et, td.Name, err)
		}
		slots = append(slots, slot{next, ev, e})
		next++
		size = max(size, next)
	}
	sv := reflect.MakeSlice(rt, size, size)
	for _, s := range slots {
		sv.Index(s.idx).Set(s.val)
	}
	lit := madeSlice(td, sv)
	if view, _, ok := SliceViewOf(lit); ok && isContainer(et) {
		for _, s := range slots { // the literal shares the containers it lists
			switch runtime.Unwrap(s.raw).(type) {
			case *runtime.Slice, *runtime.Map:
				view.SetElem(int64(s.idx), s.raw)
			}
		}
	}
	return lit
}
