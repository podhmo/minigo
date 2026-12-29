package minireflect

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"

	"github.com/podhmo/minigo/internal/runtime"
)

// IfaceWords holds the variables that the type words of interface values
// point at, one for each type. A type word can only be compared, converted
// to an integer and put back into an interface value.
type IfaceWords struct {
	mu    sync.Mutex
	types map[string]*runtime.Cell
}

// typeWord returns the type word of an interface value that holds a t.
func (w *IfaceWords) typeWord(t *RType) *runtime.Cell {
	w.mu.Lock()
	defer w.mu.Unlock()
	c := w.types[t.key]
	if c == nil {
		if w.types == nil {
			w.types = map[string]*runtime.Cell{}
		}
		c = &runtime.Cell{Elem: &runtime.GoValue{V: ifaceType{t}}}
		w.types[t.key] = c
	}
	return c
}

// ifaceType is what a type word points at.
type ifaceType struct{ t *RType }

// ViewIface returns what (*T)(p) points at when p is a pointer to an
// interface variable and T is laid out like one: two words, each an
// unsafe.Pointer or a uintptr. The first identifies the dynamic type, the second points
// at the value or is the value when that is a pointer. The result points at
// a copy of the two words, so it only serves a read. ok is false when p or
// T is something else.
func ViewIface(h Hooks, words *IfaceWords, vc runtime.VMCaller, ptd *runtime.TypeDef, p runtime.Value) (view runtime.Value, ok bool, err error) {
	e := &Env{h: h}
	td := e.elemOf(ptd)
	word := e.ifaceWordType(td, reflect.UnsafePointer)
	number := word == nil // the words are numbers
	if number {
		word = e.ifaceWordType(td, reflect.Uintptr)
	}
	if word == nil {
		return nil, false, nil
	}
	ref, ok := e.ifaceVar(vc, p)
	if !ok {
		return nil, false, nil
	}
	x, ok := runtime.Deref(ref)
	if !ok {
		return nil, false, nil
	}
	var typ, data runtime.Value = runtime.NIL, runtime.NIL
	if rv := e.valueOfValue(vc, x); rv.IsValid() {
		t := rv.Type()
		typ = words.typeWord(t)
		v := x
		x = runtime.Unwrap(x)
		_, isBox := x.(*runtime.GoValue)
		switch {
		case t.Kind() == reflect.Pointer || t.Kind() == reflect.UnsafePointer:
			if !rv.IsNil() {
				data = x
			}
		case (t.Kind() == reflect.Map || t.Kind() == reflect.Chan || t.Kind() == reflect.Func) && rv.IsNil():
		case isBox && t.rt != nil && t.rt.Kind() == reflect.Pointer:
			data = x
		default:
			data = &runtime.Cell{Elem: v, Typ: t.td}
		}
	}
	out := vc.Zero(td)
	parts := []runtime.Value{typ, data}
	for i, part := range parts {
		switch pt, _ := p.(*runtime.Named); {
		case !number:
			parts[i] = runtime.Tag(word, part)
		case isNilWord(part):
			parts[i] = runtime.Tag(word, int64(0))
		case pt == nil:
			return nil, false, nil
		default:
			if parts[i], err = vc.Convert(word, runtime.Tag(pt.Typ, part)); err != nil {
				return nil, false, err
			}
		}
	}
	switch o := runtime.Unwrap(out).(type) {
	case *runtime.Struct:
		copy(o.Fields[len(o.Fields)-2:], parts)
	case *runtime.Slice:
		o.SetElem(0, parts[0])
		o.SetElem(1, parts[1])
	default:
		return nil, false, nil
	}
	return &runtime.Cell{Elem: out, Typ: td}, true, nil
}

// StoreIface stores the two words x, of type T, as the interface value they
// make up where p points. ptd is the type *T. ok is false when p does not
// point at an interface variable or T is not laid out like one.
func StoreIface(h Hooks, vc runtime.VMCaller, ptd *runtime.TypeDef, p, x runtime.Value) (ok bool, err error) {
	e := &Env{h: h}
	word := e.ifaceWordType(e.elemOf(ptd), reflect.UnsafePointer)
	if word == nil {
		return false, nil
	}
	ref, ok := e.ifaceVar(vc, p)
	if !ok {
		return false, nil
	}
	var typ, data runtime.Value
	switch o := runtime.Unwrap(x).(type) {
	case *runtime.Struct:
		typ, data = o.Fields[len(o.Fields)-2], o.Fields[len(o.Fields)-1]
	case *runtime.Slice:
		typ, data = o.Elem(0), o.Elem(1)
	default:
		return false, nil
	}
	v, err := e.ifaceOf(vc, word, typ, data)
	if err != nil {
		return false, err
	}
	if !runtime.SetRef(ref, v) {
		return false, fmt.Errorf("unsafe: cannot store to the interface variable")
	}
	return true, nil
}

// ifaceFields is what (*T)(p) points at when a variable keeps that pointer,
// p points at an interface variable and T, a struct, is laid out like one.
type ifaceFields struct {
	h     Hooks
	words *IfaceWords
	vc    runtime.VMCaller
	ptd   *runtime.TypeDef // *T
	p     runtime.Value
	names []string // of the fields

	// the last store to the data word: what the variable holds has the type
	// to, and an element of a slice of type from converts to that by its
	// tag alone
	ref      runtime.Value
	from, to *runtime.TypeDef
}

// IfacePtr converts p to the type ptd, *T, when p is a pointer to an
// interface variable and T a struct laid out like one. The result shows the
// two words of the interface value the variable holds at the time, and a
// store to a word changes the variable. The data word is read when it is
// stored: the variable does not follow the memory it points at. ok is false
// when p or T is something else.
func IfacePtr(h Hooks, words *IfaceWords, vc runtime.VMCaller, ptd *runtime.TypeDef, p runtime.Value) (ptr runtime.Value, ok bool) {
	e := &Env{h: h}
	td := e.elemOf(ptd)
	if e.ifaceWordType(td, reflect.UnsafePointer) == nil {
		return nil, false
	}
	std := e.structTd(td)
	if std == nil {
		return nil, false
	}
	ref, ok := e.ifaceVar(vc, p)
	if !ok {
		return nil, false
	}
	f := &ifaceFields{h: h, words: words, vc: vc, ptd: ptd, p: p, names: std.Fields, ref: ref}
	return runtime.Tag(ptd, &runtime.GoValue{V: f}), true
}

// Load implements [runtime.Location].
func (f *ifaceFields) Load() (runtime.Value, bool) {
	view, ok, err := ViewIface(f.h, f.words, f.vc, f.ptd, f.p)
	if !ok || err != nil {
		return nil, false
	}
	return runtime.Deref(view)
}

// Store implements [runtime.Location].
func (f *ifaceFields) Store(x runtime.Value) bool {
	ok, err := StoreIface(f.h, f.vc, f.ptd, f.p, x)
	return ok && err == nil
}

func (f *ifaceFields) at(name string) (st *runtime.Struct, i int, err error) {
	i = slices.Index(f.names, name)
	if i < 0 {
		return nil, 0, nil
	}
	x, ok := f.Load()
	if !ok {
		return nil, 0, errors.New("unsafe: cannot read the interface variable")
	}
	st, ok = runtime.Unwrap(x).(*runtime.Struct)
	if !ok {
		return nil, 0, nil
	}
	return st, i, nil
}

// Field implements [runtime.FieldView].
func (f *ifaceFields) Field(name string) (v runtime.Value, ok bool, err error) {
	st, i, err := f.at(name)
	if st == nil {
		return nil, false, err
	}
	return st.Fields[i], true, nil
}

// SetField implements [runtime.FieldView].
func (f *ifaceFields) SetField(name string, v runtime.Value) (ok bool, err error) {
	if name == f.names[len(f.names)-1] && f.setNumber(v) {
		return true, nil
	}
	st, i, err := f.at(name)
	if st == nil {
		return false, err
	}
	st.Fields[i] = v
	ok, err = StoreIface(f.h, f.vc, f.ptd, f.p, st)
	if ok && i == len(f.names)-1 {
		f.remember(v)
	}
	return ok, err
}

// setNumber stores the data word v like the store that remember was told of.
// It reports false when this one is of another kind.
func (f *ifaceFields) setNumber(v runtime.Value) bool {
	if f.to == nil {
		return false
	}
	r, ok := runtime.Unwrap(v).(*runtime.IndexRef)
	if !ok || r.Slice() == nil || r.Slice().Typ != f.from {
		return false
	}
	old, ok := runtime.Deref(f.ref)
	if !ok || runtime.TagOf(old) != f.to {
		return false
	}
	x, ok := runtime.Deref(r)
	return ok && runtime.SetRef(f.ref, &runtime.Named{Typ: f.to, V: runtime.Unwrap(x)})
}

// remember prepares setNumber for more stores like the one of v.
func (f *ifaceFields) remember(v runtime.Value) {
	f.from, f.to = nil, nil
	r, ok := runtime.Unwrap(v).(*runtime.IndexRef)
	if !ok || r.Slice() == nil || r.Slice().Typ == nil {
		return
	}
	x, ok := runtime.Deref(f.ref)
	if !ok || runtime.TagOf(x) == nil {
		return
	}
	switch runtime.Unwrap(x).(type) {
	case int64, float64, string, bool:
		f.from, f.to = r.Slice().Typ, runtime.TagOf(x)
	}
}

// ifaceOf returns the interface value with the type word typ and the data
// word data, both of the type word.
func (e *Env) ifaceOf(vc runtime.VMCaller, word *runtime.TypeDef, typ, data runtime.Value) (runtime.Value, error) {
	typ, data = runtime.Unwrap(typ), runtime.Unwrap(data)
	if isNilWord(typ) {
		return runtime.NIL, nil
	}
	var t *RType
	if c, ok := typ.(*runtime.Cell); ok {
		if gv, ok := c.Elem.(*runtime.GoValue); ok {
			if it, ok := gv.V.(ifaceType); ok {
				t = it.t
			}
		}
	}
	if t == nil {
		return nil, fmt.Errorf("unsafe: the type word of the interface value does not come from one")
	}
	if k := t.Kind(); k == reflect.Pointer || k == reflect.UnsafePointer {
		switch {
		case t.td == nil:
			return data, nil
		case isNilWord(data):
			return &runtime.IfaceNil{Typ: t.td}, nil
		}
		return vc.Convert(t.td, runtime.Tag(word, data))
	}
	if gv, ok := data.(*runtime.GoValue); ok {
		return gv, nil
	}
	v, ok := runtime.Deref(data)
	if !ok {
		return nil, fmt.Errorf("unsafe: the data word of the interface value does not point at a %s", t.String())
	}
	// the value takes the type that the type word says, for which its own has
	// to have the same layout: a float64 becomes a type LNumber float64
	st := e.pointeeTd(vc, data)
	if t.td == nil || st == nil || e.rtypeOf(st) == t {
		return runtime.Copy(v), nil
	}
	if s := e.rtypeOf(st); s.Kind() != t.Kind() || !s.ConvertibleTo(t) {
		return nil, fmt.Errorf("unsafe: the data word of the interface value points at a %s and not at a %s", s.String(), t.String())
	}
	return vc.Convert(t.td, runtime.Copy(v))
}

func isNilWord(x runtime.Value) bool {
	switch x.(type) {
	case nil, runtime.Nil, *runtime.TypedNil, *runtime.IfaceNil:
		return true
	}
	return false
}

// ifaceVar returns the interface variable p, an unsafe.Pointer, points at.
func (e *Env) ifaceVar(vc runtime.VMCaller, p runtime.Value) (ref runtime.Value, ok bool) {
	ref, ok = scriptPointer(vc, p)
	if !ok {
		return nil, false
	}
	td := e.pointeeTd(vc, ref)
	return ref, td != nil && e.rtypeOf(td).Kind() == reflect.Interface
}

// ifaceWordType returns the type of a word of td, of the given kind, when td is
// laid out like an interface value: a struct whose last two fields have that
// type and whose others take no space, or an array of two.
func (e *Env) ifaceWordType(td *runtime.TypeDef, kind reflect.Kind) *runtime.TypeDef {
	if td == nil {
		return nil
	}
	isWord := func(td *runtime.TypeDef) bool {
		return td != nil && e.rtypeOf(td).Kind() == kind
	}
	t := e.rtypeOf(td)
	switch t.Kind() {
	case reflect.Array:
		if et := e.elemOf(td); isWord(et) && t.Len() == 2 {
			return et
		}
	case reflect.Struct:
		std := e.structTd(td)
		if std == nil {
			return nil
		}
		fts := e.fieldTypes(std)
		n := len(fts) - 2
		if n < 0 || !isWord(fts[n]) || !isWord(fts[n+1]) {
			return nil
		}
		for _, ft := range fts[:n] {
			if ft == nil || e.rtypeOf(ft).sizeOf() != 0 {
				return nil
			}
		}
		return fts[n]
	}
	return nil
}
