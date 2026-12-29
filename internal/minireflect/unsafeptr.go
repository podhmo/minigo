package minireflect

import (
	"encoding/binary"
	"errors"
	"fmt"
	"reflect"
	"sync"

	"github.com/podhmo/minigo/internal/runtime"
)

// pointerTable is the part of the engine that converts between script
// pointers and the integers a uintptr conversion gives them. A
// [runtime.VMCaller] that implements it lets [RValue.UnsafeAddr]
// results convert back to pointers.
type pointerTable interface {
	// PointerAddr returns the address of ref and records it, so that
	// PointerAt can find ref again while its referent is alive.
	PointerAddr(ref runtime.Value) (addr uint64, ok bool)
	// PointerAt returns the pointer recorded for exactly addr.
	PointerAt(addr uint64) (ref runtime.Value, ok bool)
}

// PointerAdd returns the pointer off bytes past p, an unsafe.Pointer
// value, in the amd64 layout [OffsetOf] and [SizeOf] describe. The result
// points at a field of the struct p points at (at any depth), or at
// another element of the slice or array p points into. ok is false when p
// is not a script pointer or no field or element starts at that offset.
func PointerAdd(h Hooks, vc runtime.VMCaller, p runtime.Value, off int64) (ref runtime.Value, ok bool) {
	e := &Env{h: h}
	if sp := stringPtr(p); sp != nil {
		if off < 0 || off > int64(len(sp.S)) {
			return nil, false
		}
		return &runtime.GoValue{V: &runtime.StringPtr{S: sp.S[off:]}}, true
	}
	ref, ok = scriptPointer(vc, p)
	if !ok || off == 0 {
		return ref, ok
	}
	if w, ok := flagWordAt(ref, off); ok {
		return w, true
	}
	if ir, isIndex := ref.(*runtime.IndexRef); isIndex && ir.Slice() != nil {
		et := e.pointeeTd(vc, ref)
		if et == nil {
			return nil, false
		}
		size := int64(e.rtypeOf(et).sizeOf())
		i, isInt := runtime.Unwrap(ir.Key).(int64)
		if size > 0 && isInt && (off < 0 || off >= size) {
			// gc allows an address one past the end, but no pointer in
			// this model names it.
			n := off / size
			if off%size < 0 {
				n--
			}
			if i+n < 0 || i+n >= int64(ir.Slice().Len()) {
				return nil, false
			}
			ref, off = &runtime.IndexRef{Base: ir.Base, Key: i + n}, off-n*size
		}
	}
	ref, off = e.enclosing(vc, ref, off)
	return e.fieldAt(vc, ref, off)
}

// enclosing returns a pointer to the struct that ref's field is in, and the
// offset from there, when the offset off from ref is outside of the field.
// Protobuf keeps a pointer to the first field of a message, for example, and
// finds the others from it.
func (e *Env) enclosing(vc runtime.VMCaller, ref runtime.Value, off int64) (runtime.Value, int64) {
	td := e.pointeeTd(vc, ref)
	if td == nil || off >= 0 && off < int64(e.rtypeOf(td).sizeOf()) {
		return ref, off
	}
	outer, start, ok := e.outerOf(ref)
	if !ok {
		return ref, off
	}
	return outer, off + start
}

// outerOf returns a pointer to the struct that ref, a pointer to a field,
// points into, and the offset of the field.
func (e *Env) outerOf(ref runtime.Value) (outer runtime.Value, start int64, ok bool) {
	fr, ok := ref.(*runtime.FieldRef)
	if !ok {
		return nil, 0, false
	}
	st, i, ok := fr.Find()
	if !ok {
		return nil, 0, false
	}
	std := e.structTd(st.Def)
	if std == nil {
		return nil, 0, false
	}
	fts := e.fieldTypes(std)
	if i >= len(fts) {
		return nil, 0, false
	}
	outer = &runtime.Cell{Elem: st, Typ: std}
	if x, isRef := runtime.Deref(fr.Base); isRef && runtime.Unwrap(x) == runtime.Value(st) {
		outer = runtime.Unwrap(fr.Base) // the pointer the script made
	}
	return outer, int64(fieldOffset(e.rtypeOf(std), fts, i)), true
}

// fieldAt descends from ref to the field that starts off bytes into its
// referent.
func (e *Env) fieldAt(vc runtime.VMCaller, ref runtime.Value, off int64) (runtime.Value, bool) {
	for off != 0 {
		next, start, ok := e.partAt(vc, ref, off)
		if !ok {
			return nil, false
		}
		ref, off = next, off-start
	}
	return ref, true
}

// partAt returns a pointer to the field or array element of ref's
// referent that covers byte off, and the byte that part starts at.
func (e *Env) partAt(vc runtime.VMCaller, ref runtime.Value, off int64) (part runtime.Value, start int64, ok bool) {
	v, ok := runtime.Deref(ref)
	if !ok || off < 0 {
		return nil, 0, false
	}
	switch x := runtime.Unwrap(v).(type) {
	case *runtime.Struct:
		std := e.structTd(x.Def)
		if std == nil {
			return nil, 0, false
		}
		fts, t := e.fieldTypes(std), e.rtypeOf(std)
		for i := range min(len(fts), len(x.Fields)) {
			if fts[i] == nil {
				return nil, 0, false
			}
			start, size := int64(fieldOffset(t, fts, i)), int64(e.rtypeOf(fts[i]).sizeOf())
			if off < start || off >= start+size {
				continue
			}
			return &runtime.FieldRef{Base: x, Name: std.Fields[i], Path: runtime.NewFieldPath(i)}, start, true
		}
	case *runtime.Slice:
		td := e.pointeeTd(vc, ref)
		if td == nil || e.rtypeOf(td).Kind() != reflect.Array {
			return nil, 0, false
		}
		et := e.elemOf(td)
		if et == nil {
			return nil, 0, false
		}
		size := int64(e.rtypeOf(et).sizeOf())
		if size == 0 || off/size >= int64(x.Len()) {
			return nil, 0, false
		}
		return &runtime.IndexRef{Base: x, Key: off / size}, off / size * size, true
	}
	return nil, 0, false
}

// emptyFieldAt returns a pointer to the field of type t, a type of size 0,
// that starts off bytes into the struct ref points to, or nil. Such a field
// shares its address with the field after it.
func (e *Env) emptyFieldAt(ref runtime.Value, off int64, t *RType) runtime.Value {
	if t.sizeOf() != 0 {
		return nil
	}
	v, _ := runtime.Deref(ref)
	x, ok := runtime.Unwrap(v).(*runtime.Struct)
	if !ok {
		return nil
	}
	std := e.structTd(x.Def)
	if std == nil {
		return nil
	}
	fts, st := e.fieldTypes(std), e.rtypeOf(std)
	for i := range min(len(fts), len(x.Fields)) {
		if fts[i] == nil {
			return nil
		}
		if e.rtypeOf(fts[i]) == t && int64(fieldOffset(st, fts, i)) == off {
			return &runtime.FieldRef{Base: x, Name: std.Fields[i], Path: runtime.NewFieldPath(i)}
		}
	}
	return nil
}

// scriptPointer returns the script pointer behind p, an unsafe.Pointer
// value or the integer a uintptr conversion gave one.
func scriptPointer(vc runtime.VMCaller, p runtime.Value) (runtime.Value, bool) {
	p = runtime.Unwrap(p)
	if np, ok := runtime.NumberPtrOf(p); ok {
		return np.Origin(), true
	}
	if gv, ok := p.(*runtime.GoValue); ok {
		if h, ok := gv.V.(*headerVar); ok {
			return h.ref, true
		}
	}
	var addr uint64
	switch x := p.(type) {
	case int64:
		addr = uint64(x)
	case uint64:
		addr = x
	default:
		_, ok := runtime.Deref(p)
		return p, ok
	}
	pt, ok := vc.(pointerTable)
	if !ok {
		return nil, false
	}
	return pt.PointerAt(addr)
}

// pointeeTd returns the declared type of the variable ref points at, or
// nil when it has none.
func (e *Env) pointeeTd(vc runtime.VMCaller, ref runtime.Value) *runtime.TypeDef {
	switch r := ref.(type) {
	case *runtime.Cell:
		if r.Typ != nil {
			return r.Typ
		}
	case *runtime.FieldRef:
		if st, i, ok := r.Find(); ok {
			if std := e.structTd(st.Def); std != nil {
				if fts := e.fieldTypes(std); i < len(fts) {
					return fts[i]
				}
			}
			return nil
		}
	case *runtime.IndexRef:
		if sl := r.Slice(); sl != nil && sl.Typ != nil {
			return e.elemOf(sl.Typ)
		}
	}
	if v, ok := runtime.Deref(ref); ok && vc != nil {
		return vc.TypeOf(v)
	}
	return nil
}

func (e *Env) newAt(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("reflect.NewAt needs 2 args, got %d", len(args))
	}
	t := asRType(args[0])
	if t == nil {
		return nil, fmt.Errorf("reflect.NewAt: arg is %T, not a reflect.Type", args[0])
	}
	if rv, ok := e.hostAddrs.find(args[1], t); ok {
		return e.boxValue(e.wrapHost(vc, rv.Addr())), nil
	}
	if isNilWord(runtime.Unwrap(args[1])) {
		td := t.td
		if td == nil {
			td = e.variableTwin(t.rt)
		}
		if td == nil && t.rt.Kind() == reflect.Pointer {
			if et := e.variableTwin(t.rt.Elem()); et != nil {
				td = e.pointerTd(et)
			}
		}
		if td == nil {
			return e.boxValue(e.wrapHost(vc, reflect.Zero(reflect.PointerTo(t.rt)))), nil
		}
		pt := e.pointerTd(td)
		return e.boxValue(&RValue{e: e, vc: vc, val: &runtime.TypedNil{Typ: pt}, td: pt}), nil
	}
	ref, ok := scriptPointer(vc, args[1])
	if !ok {
		return nil, fmt.Errorf("reflect.NewAt(%s): the address is not one minigo can turn back into a pointer", t.String())
	}
	// a struct and its first field share an address, so ref may be the
	// outer one of the two, or the inner one.
	for p := ref; ; {
		if td := e.pointeeTd(vc, p); td != nil && e.rtypeOf(td) == t {
			ref = p
			break
		}
		outer, start, ok := e.outerOf(p)
		if ok {
			if z := e.emptyFieldAt(outer, start, t); z != nil {
				ref = z
				break
			}
		}
		if !ok || start != 0 {
			break
		}
		p = outer
	}
	for {
		td := e.pointeeTd(vc, ref)
		if td == nil {
			return nil, fmt.Errorf("reflect.NewAt(%s): the type of the variable at the address is unknown", t.String())
		}
		if e.rtypeOf(td) == t {
			return e.boxValue(&RValue{e: e, vc: vc, val: ref, td: e.pointerTd(td)}), nil
		}
		if z := e.emptyFieldAt(ref, 0, t); z != nil {
			ref = z
			continue
		}
		part, _, ok := e.partAt(vc, ref, 0)
		if !ok {
			return nil, fmt.Errorf("reflect.NewAt(%s): the variable at the address is a %s; reading memory as another type is not supported", t.String(), e.rtypeOf(td).String())
		}
		ref = part
	}
}

// hostAddrs remembers the latest host variables whose address
// [RValue.UnsafeAddr] gave out, so that reflect.NewAt can point at them.
// The pointer keeps the access rights of the value the address came from:
// an unexported field stays read-only, unlike in gc, because the fields of
// a host value can be the interpreter's own state. Code that asks
// CanInterface first sees the difference, and any other use panics.
//
// Only a few are kept, since Go requires the address to be converted in
// the expression that calls UnsafeAddr.
type hostAddrs struct {
	mu   sync.Mutex
	vars [16]hostVar
	next int
}

type hostVar struct {
	addr uintptr
	rv   reflect.Value
}

func (h *hostAddrs) add(addr uintptr, rv reflect.Value) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.vars[h.next] = hostVar{addr, rv}
	h.next = (h.next + 1) % len(h.vars)
}

// find returns the remembered variable of type t at the address p holds.
func (h *hostAddrs) find(p runtime.Value, t *RType) (reflect.Value, bool) {
	var addr uintptr
	switch x := runtime.Unwrap(p).(type) {
	case int64:
		addr = uintptr(x)
	case uint64:
		addr = uintptr(x)
	default:
		return reflect.Value{}, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.vars {
		// the newest first
		v := h.vars[(h.next-1-i+2*len(h.vars))%len(h.vars)]
		if v.rv.IsValid() && v.addr == addr && t.e.hostTypeOf(v.rv.Type()) == t {
			return v.rv, true
		}
	}
	return reflect.Value{}, false
}

// ViewAs returns what (*T)(p) points at when the variable at p, an
// unsafe.Pointer, has another layout than T: ptd is the type *T. The
// result points at a copy, so it only serves a read. These are the views
// Go code takes of memory without depending on more than the documented
// layouts:
//
//   - a []byte as a string and a string as a []byte
//   - a string or a slice as a struct of its pointer, length and
//     capacity, and such a struct as a string or a slice
//   - a pointer as an unsafe.Pointer, and a string or a slice as one that
//     points at its first element
//   - a number as a number of another type and at most its size
//   - several bytes of a []byte or a byte array as a number, or as an array
//     or a struct of numbers
//   - a number as an array of numbers of at most its size
//   - a struct as one with the same field types under other names
//   - a struct or an array as its first field or element
//   - a slice or a map of interface values as one of another interface type
//
// ok is false when the two have the same layout or p is none of these.
func ViewAs(h Hooks, vc runtime.VMCaller, ptd *runtime.TypeDef, p runtime.Value) (view runtime.Value, ok bool, err error) {
	e := &Env{h: h}
	td := e.elemOf(ptd)
	if td == nil {
		return nil, false, nil
	}
	t := e.rtypeOf(td)
	cell := func(v runtime.Value) (runtime.Value, bool, error) {
		return &runtime.Cell{Elem: v, Typ: td}, true, nil
	}
	if ht := headerTypeOf(td); ht != nil {
		return e.headerVarAt(vc, ptd, ht, p)
	}
	if h, ok := reflectHeaderAt(p); ok && isHeaderKind(t.Kind()) {
		v, err := fromReflectHeader(vc, td, t.Kind(), h)
		if err != nil {
			return nil, false, fmt.Errorf("unsafe: cannot read a %s as a %s: %w", h.Type().String(), t.String(), err)
		}
		return cell(v)
	}
	if sp := stringPtr(p); sp != nil {
		if t.Kind() != reflect.Uint8 || sp.S == "" {
			return nil, false, nil
		}
		v, err := vc.Convert(td, int64(sp.S[0]))
		if err != nil {
			return nil, false, err
		}
		return cell(v)
	}
	ref, ok := scriptPointer(vc, p)
	if !ok {
		return nil, false, nil
	}
	for {
		src := e.pointeeTd(vc, ref)
		if src == nil {
			return nil, false, nil
		}
		s := e.rtypeOf(src)
		if s == t {
			return ref, true, nil
		}
		x, ok := runtime.Deref(ref)
		if !ok {
			return nil, false, nil
		}
		x = runtime.Unwrap(x)
		sk, tk := s.Kind(), t.Kind()
		if tk == reflect.Array || tk == reflect.Struct {
			if s, i, ok := e.bytesFrom(ref, x, src); ok && e.isNumbers(td) {
				if uint64(i)+uint64(t.sizeOf()) > uint64(s.Len()) {
					return nil, false, fmt.Errorf("unsafe: reading %d bytes as a %s goes past their end", s.Len()-i, t.String())
				}
				v, err := e.decode(vc, td, vc.Zero(td), s, i)
				if err != nil {
					return nil, false, err
				}
				return cell(v)
			}
		}
		switch {
		case isHeaderKind(sk) && tk == reflect.Struct:
			return e.headerOf(vc, td, x)
		case isHeaderKind(tk) && (sk != tk && isHeaderKind(sk) || sk == reflect.Struct && e.isHeader(src)):
			data, n, c, ok := headerParts(x)
			if !ok {
				return nil, false, fmt.Errorf("unsafe: cannot read a %s as a %s: its pointer is not one to a string or a slice", s.String(), t.String())
			}
			v, err := fromHeader(vc, td, tk, data, n, c)
			if err != nil {
				return nil, false, fmt.Errorf("unsafe: cannot read a %s as a %s: %w", s.String(), t.String(), err)
			}
			return cell(v)
		case sk == reflect.Pointer && tk == reflect.UnsafePointer:
			v, err := vc.Convert(td, x)
			if err != nil {
				return nil, false, err
			}
			return cell(v)
		case isHeaderKind(sk) && tk == reflect.UnsafePointer:
			// the first word of the header points at the elements
			data, _, _, ok := headerParts(x)
			if !ok {
				return nil, false, nil
			}
			if data == nil {
				data = runtime.NIL
			}
			return cell(runtime.Tag(td, data))
		case isNumKind(sk) && tk == reflect.Array && e.isNumbers(td):
			if t.sizeOf() > s.sizeOf() {
				return nil, false, fmt.Errorf("unsafe: reading a %s as a %s goes past its end", s.String(), t.String())
			}
			mem := binary.LittleEndian.AppendUint64(nil, bitsOf(sk, x))
			v, err := e.decode(vc, td, vc.Zero(td), runtime.NewByteSlice(mem, nil), 0)
			if err != nil {
				return nil, false, err
			}
			return cell(v)
		case isNumKind(sk) && isNumKind(tk):
			if sk == tk {
				return nil, false, nil
			}
			if s, i, ok := bytesAt(sk, ref, t.sizeOf()); ok {
				var b [8]byte
				for j := range t.sizeOf() {
					b[j] = byte(intOf(runtime.Unwrap(s.Elem(i + int64(j)))))
				}
				v, err := vc.Convert(td, runtime.NumberOf(tk, binary.LittleEndian.Uint64(b[:])))
				if err != nil {
					return nil, false, err
				}
				return cell(v)
			}
			if t.sizeOf() > s.sizeOf() {
				return nil, false, fmt.Errorf("unsafe: reading a %s as a %s goes past its end", s.String(), t.String())
			}
			v, err := vc.Convert(td, runtime.NumberOf(tk, bitsOf(sk, x)))
			if err != nil {
				return nil, false, err
			}
			return cell(v)
		case (sk == reflect.Slice || sk == reflect.Map) && sk == tk && e.ifaceElems(s, t):
			switch x := x.(type) {
			case *runtime.TypedNil:
				return cell(&runtime.TypedNil{Typ: td})
			case *runtime.Slice:
				h := *x
				h.Typ = td
				return cell(&h)
			case *runtime.Map:
				h := x.Header()
				h.Typ = td
				return cell(h)
			}
			return nil, false, nil
		case sk == reflect.Struct && tk == reflect.Struct && e.sameFields(src, td):
			st, isStruct := x.(*runtime.Struct)
			out, zeroed := runtime.Unwrap(vc.Zero(td)).(*runtime.Struct)
			if !isStruct || !zeroed {
				return nil, false, nil
			}
			for i, f := range st.Fields {
				out.Fields[i] = runtime.Copy(f)
			}
			return cell(runtime.Tag(td, out))
		case sk == reflect.Struct && tk != reflect.Struct, sk == reflect.Array && tk != reflect.Array:
			if ref, _, ok = e.partAt(vc, ref, 0); !ok {
				return nil, false, nil
			}
		default:
			return nil, false, nil
		}
	}
}

// ifaceElems reports whether s and t, both slice or both map types, hold
// interface values, of one key type for a map. Code overwrites a []any with
// the elements of a []Node in place this way.
func (e *Env) ifaceElems(s, t *RType) bool {
	return s.Elem().Kind() == reflect.Interface && t.Elem().Kind() == reflect.Interface &&
		(s.Kind() != reflect.Map || s.Key() == t.Key())
}

// bytesFrom finds the bytes that start at ref, a pointer to x of type td: x
// is a byte array, or an element of a slice or array of bytes.
func (e *Env) bytesFrom(ref, x runtime.Value, td *runtime.TypeDef) (s *runtime.Slice, i int64, ok bool) {
	switch e.rtypeOf(td).Kind() {
	case reflect.Array:
		s, ok = x.(*runtime.Slice)
		et := e.elemOf(td)
		return s, 0, ok && et != nil && e.rtypeOf(et).Kind() == reflect.Uint8
	case reflect.Uint8:
		r, isElem := ref.(*runtime.IndexRef)
		if !isElem || r.Slice() == nil {
			return nil, 0, false
		}
		i, ok = runtime.Unwrap(r.Key).(int64)
		return r.Slice(), i, ok
	}
	return nil, 0, false
}

// isNumbers reports whether td, an array or a struct, is made of numbers
// only.
func (e *Env) isNumbers(td *runtime.TypeDef) bool {
	switch k := e.rtypeOf(td).Kind(); k {
	case reflect.Array:
		et := e.elemOf(td)
		return et != nil && e.isNumbers(et)
	case reflect.Struct:
		std := e.structTd(td)
		if std == nil {
			return false
		}
		for _, ft := range e.fieldTypes(std) {
			if ft == nil || !e.isNumbers(ft) {
				return false
			}
		}
		return true
	default:
		return isNumKind(k)
	}
}

// decode returns v, the zero value of the type td that isNumbers accepts,
// with its numbers read from the bytes of s from i on.
func (e *Env) decode(vc runtime.VMCaller, td *runtime.TypeDef, v runtime.Value, s *runtime.Slice, i int64) (runtime.Value, error) {
	t := e.rtypeOf(td)
	switch x := runtime.Unwrap(v).(type) {
	case *runtime.Slice:
		et := e.elemOf(td)
		size := int64(e.rtypeOf(et).sizeOf())
		for j := range x.Len() {
			el, err := e.decode(vc, et, x.Elem(j), s, i+j*size)
			if err != nil {
				return nil, err
			}
			x.SetElem(j, el)
		}
		return v, nil
	case *runtime.Struct:
		fts := e.fieldTypes(e.structTd(td))
		for j := range x.Fields {
			f, err := e.decode(vc, fts[j], x.Fields[j], s, i+int64(fieldOffset(t, fts, j)))
			if err != nil {
				return nil, err
			}
			x.Fields[j] = f
		}
		return v, nil
	}
	var b [8]byte
	for j := range int64(t.sizeOf()) {
		b[j] = byte(intOf(runtime.Unwrap(s.Elem(i + j))))
	}
	return vc.Convert(td, runtime.NumberOf(t.Kind(), binary.LittleEndian.Uint64(b[:])))
}

// ViewSlice is unsafe.Slice(p, n) for a pointer p of type *T that points at
// a number of another type than T: a slice of type typ whose numbers are read
// from the memory p points into. It is a copy, so it is an error unless
// readOnly says that nobody stores to it. ok is false when p points at a T
// or at anything but a number, so that the call is an ordinary one.
func ViewSlice(h Hooks, vc runtime.VMCaller, ptd, typ *runtime.TypeDef, p runtime.Value, n int64, readOnly bool) (view runtime.Value, ok bool, err error) {
	e := &Env{h: h}
	td := e.elemOf(ptd)
	ref, isPtr := scriptPointer(vc, p)
	if td == nil || !isPtr {
		return nil, false, nil
	}
	src := e.pointeeTd(vc, ref)
	if src == nil {
		return nil, false, nil
	}
	s, t := e.rtypeOf(src), e.rtypeOf(td)
	if s.Kind() == t.Kind() || !isNumKind(s.Kind()) || !isNumKind(t.Kind()) {
		return nil, false, nil
	}
	if !readOnly {
		return nil, false, fmt.Errorf("unsafe.Slice: a view of %s numbers as %s is supported only where the code reads it and nothing else", s.String(), t.String())
	}
	if n < 0 {
		return nil, false, errors.New("unsafe.Slice: len out of range")
	}
	elem := func(i int64) runtime.Value { v, _ := runtime.Deref(ref); return v }
	have := int64(1)
	if r, isElem := ref.(*runtime.IndexRef); isElem {
		sl := r.Slice()
		from, isInt := runtime.Unwrap(r.Key).(int64)
		if sl == nil || !isInt {
			return nil, false, nil
		}
		have = sl.Cap() - from
		full := sl.Reslice(from, sl.Cap(), sl.Cap(), sl.Typ, true)
		elem = full.Elem
	}
	size, tsize := int64(s.sizeOf()), int64(t.sizeOf())
	if n > have*size/tsize {
		return nil, false, fmt.Errorf("unsafe.Slice: %d values of type %s go past the end of the %d of type %s", n, t.String(), have, s.String())
	}
	mem := make([]byte, (n*tsize+size-1)/size*size+8)
	for i := int64(0); i*size < n*tsize; i++ {
		// the bytes past an element's size are the next one's
		binary.LittleEndian.PutUint64(mem[i*size:], bitsOf(s.Kind(), runtime.Unwrap(elem(i))))
	}
	if t.Kind() == reflect.Uint8 && runtime.ByteTyp(td) {
		return runtime.NewByteSlice(mem[:n:n], typ), true, nil
	}
	elems := make([]runtime.Value, n)
	for i := range elems {
		if elems[i], err = vc.Convert(td, runtime.NumberOf(t.Kind(), binary.LittleEndian.Uint64(append(mem[int64(i)*tsize:int64(i+1)*tsize:int64(i+1)*tsize], make([]byte, 8)...)))); err != nil {
			return nil, false, err
		}
	}
	return runtime.NewSlice(elems, typ), true, nil
}

// bytesAt finds the size bytes from ref on when ref points at an element,
// of kind k, of a slice or array of bytes. ok is false when they are not
// that many or size is that of the element.
func bytesAt(k reflect.Kind, ref runtime.Value, size uintptr) (s *runtime.Slice, i int64, ok bool) {
	r, isElem := ref.(*runtime.IndexRef)
	if !isElem || k != reflect.Uint8 || size == 1 {
		return nil, 0, false
	}
	s = r.Slice()
	i, isInt := runtime.Unwrap(r.Key).(int64)
	if s == nil || !isInt || i < 0 || i+int64(size) > s.Len() {
		return nil, 0, false
	}
	return s, i, true
}

// StoreAs stores x, a number or an unsafe.Pointer of type T, where p, an
// unsafe.Pointer, points: at a pointer, a number of the same kind or bytes,
// possibly the first of a struct or an array. ptd is the type *T. ok is false when p points at
// anything else, so that the store is an ordinary one.
func StoreAs(h Hooks, vc runtime.VMCaller, ptd *runtime.TypeDef, p, x runtime.Value) (ok bool, err error) {
	e := &Env{h: h}
	td := e.elemOf(ptd)
	ref, isPtr := scriptPointer(vc, p)
	if td == nil || !isPtr {
		return false, nil
	}
	t := e.rtypeOf(td)
	if k := t.Kind(); k == reflect.Struct || k == reflect.Array {
		return false, nil // x is a composite literal, stored as a whole
	}
	for {
		src := e.pointeeTd(vc, ref)
		if src == nil {
			return false, nil
		}
		s := e.rtypeOf(src)
		if k := s.Kind(); k == reflect.Struct || k == reflect.Array {
			if ref, _, ok = e.partAt(vc, ref, 0); !ok {
				return false, nil
			}
			continue
		}
		if s.Kind() == t.Kind() || s.Kind() == reflect.Pointer && t.Kind() == reflect.UnsafePointer {
			v, err := vc.Convert(src, x)
			return err == nil && runtime.SetRef(ref, v), err
		}
		bytes, i, ok := bytesAt(s.Kind(), ref, t.sizeOf())
		if !ok {
			return false, nil
		}
		var b [8]byte
		binary.LittleEndian.PutUint64(b[:], bitsOf(t.Kind(), runtime.Unwrap(x)))
		for j := range t.sizeOf() {
			v, err := vc.Convert(src, int64(b[j]))
			if err != nil {
				return false, err
			}
			bytes.SetElem(i+int64(j), v)
		}
		return true, nil
	}
}

// stringPtr returns the string pointer p boxes, or nil.
func stringPtr(p runtime.Value) *runtime.StringPtr {
	if gv, ok := runtime.Unwrap(p).(*runtime.GoValue); ok {
		sp, _ := gv.V.(*runtime.StringPtr)
		return sp
	}
	return nil
}

func isHeaderKind(k reflect.Kind) bool { return k == reflect.String || k == reflect.Slice }

func isNumKind(k reflect.Kind) bool {
	return reflect.Bool <= k && k <= reflect.Float64
}

// isHeader reports whether the struct type td is laid out like a string
// or slice header: a pointer and one or two ints.
func (e *Env) isHeader(td *runtime.TypeDef) bool {
	fts := e.fieldTypes(e.structTd(td))
	if len(fts) != 2 && len(fts) != 3 {
		return false
	}
	for i, ft := range fts {
		if ft == nil {
			return false
		}
		k := e.rtypeOf(ft).Kind()
		if i == 0 && k != reflect.UnsafePointer || i > 0 && k != reflect.Int {
			return false
		}
	}
	return true
}

// sameFields reports whether the struct types a and b have the same field
// types in the same order.
func (e *Env) sameFields(a, b *runtime.TypeDef) bool {
	as, bs := e.structTd(a), e.structTd(b)
	if as == nil || bs == nil || len(as.Fields) != len(bs.Fields) {
		return false
	}
	bts := e.fieldTypes(bs)
	for i, at := range e.fieldTypes(as) {
		if at == nil || bts[i] == nil || e.rtypeOf(at) != e.rtypeOf(bts[i]) {
			return false
		}
	}
	return true
}

// headerParts splits a string, a slice or a header struct into the
// pointer, length and capacity its header holds. data is nil for a nil
// pointer.
func headerParts(x runtime.Value) (data runtime.Value, n, c int64, ok bool) {
	if gv, isHost := x.(*runtime.GoValue); isHost {
		if rv := reflect.ValueOf(gv.V); rv.Kind() == reflect.Slice && rv.Type().Elem().Kind() == reflect.Uint8 {
			if rv.IsNil() {
				return nil, 0, 0, true
			}
			x = runtime.NewByteSlice(rv.Bytes(), nil) // a json.RawMessage
		}
	}
	switch x := x.(type) {
	case string:
		if x == "" {
			return nil, 0, 0, true
		}
		return &runtime.GoValue{V: &runtime.StringPtr{S: x}}, int64(len(x)), int64(len(x)), true
	case *runtime.Slice:
		// one without capacity, which is not nil, points at no element
		return &runtime.IndexRef{Base: x.Reslice(0, x.Cap(), x.Cap(), x.Typ, true), Key: int64(0)}, x.Len(), x.Cap(), true
	case runtime.Nil, *runtime.TypedNil:
		return nil, 0, 0, true
	case *runtime.Struct:
		words := make([]int64, 0, 2)
		for _, f := range x.Fields[1:] {
			w, isInt := runtime.Unwrap(f).(int64)
			if !isInt {
				return nil, 0, 0, false
			}
			words = append(words, w)
		}
		n, c = words[0], words[len(words)-1]
		switch p := runtime.Unwrap(x.Fields[0]).(type) {
		case runtime.Nil, *runtime.TypedNil:
			return nil, n, c, true
		case *runtime.IndexRef:
			return p, n, c, p.Slice() != nil
		case *runtime.GoValue:
			return p, n, c, stringPtr(p) != nil
		}
	}
	return nil, 0, 0, false
}

// fromHeader builds the string or slice of type td whose header holds
// data, n and c. It checks what gc trusts: the bytes must exist.
func fromHeader(vc runtime.VMCaller, td *runtime.TypeDef, k reflect.Kind, data runtime.Value, n, c int64) (runtime.Value, error) {
	if data == nil {
		if n != 0 {
			return nil, fmt.Errorf("the pointer is nil and the length is %d", n)
		}
		return vc.Zero(td), nil
	}
	if k == reflect.String {
		c = n // the header has no capacity
	}
	if sp := stringPtr(data); sp != nil {
		// a capacity past the end of the string cannot be used in gc
		// either; code that fills it in carelessly only reads the length
		c = min(c, int64(len(sp.S)))
		if n < 0 || n > c || c > int64(len(sp.S)) {
			return nil, fmt.Errorf("length %d and capacity %d are out of range for %d bytes", n, c, len(sp.S))
		}
		if k == reflect.String {
			return vc.Convert(td, sp.S[:n])
		}
		// gc's slice shares the string's memory, where a store faults
		b := make([]byte, n, c)
		copy(b[:c], sp.S)
		return vc.Convert(td, runtime.NewByteSlice(b, runtime.BytesOf("").Typ))
	}
	ref, isElem := data.(*runtime.IndexRef)
	if !isElem || ref.Slice() == nil {
		return nil, fmt.Errorf("the pointer is not one to an element of a slice")
	}
	sl := ref.Slice()
	i, ok := runtime.Unwrap(ref.Key).(int64)
	if !ok || n < 0 || n > c || i+c > sl.Cap() {
		return nil, fmt.Errorf("length %d and capacity %d are out of range for %d elements", n, c, sl.Cap()-i)
	}
	return vc.Convert(td, sl.Reslice(i, i+n, i+c, sl.Typ, true))
}

// headerOf returns a pointer to a struct of type td that holds the header
// of x, a string or a slice.
func (e *Env) headerOf(vc runtime.VMCaller, td *runtime.TypeDef, x runtime.Value) (runtime.Value, bool, error) {
	if !e.isHeader(td) {
		return nil, false, fmt.Errorf("unsafe: reading a string or slice header as %s is not supported: want fields of type unsafe.Pointer and int", e.rtypeOf(td).String())
	}
	data, n, c, ok := headerParts(x)
	st, isStruct := runtime.Unwrap(vc.Zero(td)).(*runtime.Struct)
	if !ok || !isStruct {
		return nil, false, nil
	}
	if _, isString := x.(string); isString && len(st.Fields) == 3 {
		return nil, false, fmt.Errorf("unsafe: reading a string as %s goes past its end", e.rtypeOf(td).String())
	}
	if data != nil {
		st.Fields[0] = runtime.Tag(e.fieldTypes(e.structTd(td))[0], data)
	}
	st.Fields[1] = n
	if len(st.Fields) == 3 {
		st.Fields[2] = c
	}
	return &runtime.Cell{Elem: runtime.Tag(td, st), Typ: td}, true, nil
}

// bitsOf returns the memory of x, a number of kind k.
func bitsOf(k reflect.Kind, x runtime.Value) uint64 {
	if bits, ok := runtime.NumberBits(k, x); ok {
		return bits
	}
	return uint64(intOf(x))
}

// IsArrayPtr reports whether ptd is a type *[N]T.
func IsArrayPtr(h Hooks, ptd *runtime.TypeDef) bool {
	e := &Env{h: h}
	td := e.elemOf(ptd)
	return td != nil && e.rtypeOf(td).Kind() == reflect.Array
}
