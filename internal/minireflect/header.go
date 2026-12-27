package minireflect

import (
	"fmt"
	"reflect"

	"github.com/podhmo/minigo/internal/runtime"
)

// Scripts still use the two header types, although Go deprecates them.
var (
	//lint:ignore SA1019 bound for scripts
	stringHeaderType = reflect.TypeFor[reflect.StringHeader]()
	//lint:ignore SA1019 bound for scripts
	sliceHeaderType = reflect.TypeFor[reflect.SliceHeader]()
)

// headerVar is what a *reflect.StringHeader or *reflect.SliceHeader points
// at that was converted from the pointer ref to a string or slice variable.
// Its fields show the header of the variable, and a store to one changes
// the variable as soon as the fields describe a value that exists: code
// sets them one by one, so a pointer can be there before its length.
type headerVar struct {
	// The fields scripts use, found by name. A string has no Cap; the
	// compiler of the script does not know, so [headerVar.StoreField]
	// refuses it.
	Data uintptr
	Len  int
	Cap  int

	e       *Env
	vc      runtime.VMCaller
	ref     runtime.Value
	td      *runtime.TypeDef // the type of the variable
	data    runtime.Value    // what Data is the address of, kept alive
	last    header           // the variable when the fields were last in step
	dataSet bool             // Data was stored since then
}

type header struct {
	data uintptr
	n, c int64
}

// headerTypeOf returns the header type of package reflect td is, or nil.
func headerTypeOf(td *runtime.TypeDef) reflect.Type {
	if td == nil || td.HostNew == nil {
		return nil
	}
	switch td.Name {
	case "reflect.StringHeader":
		return stringHeaderType
	case "reflect.SliceHeader":
		return sliceHeaderType
	}
	return nil
}

// headerVarAt converts p, an unsafe.Pointer to a string or a slice, to the
// pointer type ptd whose element is the header type ht. ok is false when p
// points at a ht already.
func (e *Env) headerVarAt(vc runtime.VMCaller, ptd *runtime.TypeDef, ht reflect.Type, p runtime.Value) (runtime.Value, bool, error) {
	if h, ok := reflectHeaderAt(p); ok && h.Type() == ht {
		return nil, false, nil
	}
	want := reflect.String
	if ht == sliceHeaderType {
		want = reflect.Slice
	}
	ref, ok := scriptPointer(vc, p)
	if !ok {
		return nil, false, nil
	}
	td := e.pointeeTd(vc, ref)
	if td == nil || e.rtypeOf(td).Kind() != want {
		return nil, false, fmt.Errorf("unsafe: a *%s must point at a %s", ht, want)
	}
	h := &headerVar{e: e, vc: vc, ref: ref, td: td}
	h.load(true)
	return runtime.Tag(ptd, &runtime.GoValue{V: h}), true, nil
}

// current returns the header of the variable.
func (h *headerVar) current() (header, runtime.Value) {
	x, _ := runtime.Deref(h.ref)
	x = runtime.Unwrap(x)
	data, n, c, ok := headerParts(x)
	if !ok || data == nil {
		return header{n: n, c: c}, nil
	}
	if sl, isSlice := x.(*runtime.Slice); isSlice && n > 0 {
		// the variable's own slice stays alive with the variable
		data = &runtime.IndexRef{Base: sl, Key: int64(0)}
	}
	pt, ok := h.vc.(pointerTable)
	if !ok {
		return header{n: n, c: c}, nil
	}
	addr, _ := pt.PointerAddr(data)
	return header{uintptr(addr), n, c}, data
}

func (h *headerVar) load(force bool) {
	cur, data := h.current()
	if !force && cur == h.last {
		return // the fields may hold a part of the next value
	}
	h.last, h.data, h.dataSet = cur, data, false
	h.Data, h.Len, h.Cap = cur.data, int(cur.n), int(cur.c)
}

// LoadFields implements [runtime.FieldSyncer].
func (h *headerVar) LoadFields() { h.load(false) }

// StoreField implements [runtime.FieldSyncer].
func (h *headerVar) StoreField(name string) error {
	k := h.e.rtypeOf(h.td).Kind()
	n, c := int64(h.Len), int64(h.Cap)
	switch {
	case name == "Data":
		h.dataSet = true
	case name == "Cap" && k == reflect.String:
		return fmt.Errorf("a string header has no Cap")
	}
	if n < 0 || c < 0 {
		return fmt.Errorf("the header has length %d and capacity %d", n, c)
	}
	if k == reflect.String || c < n {
		c = n // Cap is still to come
	}
	if name == "Data" {
		var err error
		if h.data, err = dataAt(h.vc, uint64(h.Data)); err != nil {
			return err
		}
	}
	if h.data == nil && n != 0 {
		return nil // the pointer is still to come
	}
	v, err := fromHeader(h.vc, h.td, k, h.data, n, c)
	if err != nil {
		if name == "Data" || !h.dataSet && name == "Len" {
			return nil // the length is still to come, or the pointer
		}
		return err
	}
	if !runtime.SetRef(h.ref, v) {
		return fmt.Errorf("cannot store to the variable")
	}
	h.last, _ = h.current()
	return nil
}

// reflectHeaderAt returns the reflect.StringHeader or reflect.SliceHeader
// p, an unsafe.Pointer, points at.
func reflectHeaderAt(p runtime.Value) (reflect.Value, bool) {
	p = runtime.Unwrap(p)
	if _, ok := p.(*runtime.GoValue); !ok {
		x, ok := runtime.Deref(p)
		if !ok {
			return reflect.Value{}, false
		}
		p = runtime.Unwrap(x)
	}
	gv, ok := p.(*runtime.GoValue)
	if !ok || gv.V == nil {
		return reflect.Value{}, false
	}
	rv := reflect.ValueOf(gv.V)
	if rv.Kind() == reflect.Pointer && !rv.IsNil() {
		rv = rv.Elem()
	}
	return rv, rv.Type() == stringHeaderType || rv.Type() == sliceHeaderType
}

// fromReflectHeader builds the string or slice of type td that h describes.
func fromReflectHeader(vc runtime.VMCaller, td *runtime.TypeDef, k reflect.Kind, h reflect.Value) (runtime.Value, error) {
	addr, n := h.FieldByName("Data").Uint(), h.FieldByName("Len").Int()
	c := n
	if f := h.FieldByName("Cap"); f.IsValid() {
		c = f.Int()
	} else if k == reflect.Slice {
		return nil, fmt.Errorf("it has no capacity")
	}
	data, err := dataAt(vc, addr)
	if err != nil {
		return nil, err
	}
	return fromHeader(vc, td, k, data, n, c)
}

// dataAt returns the pointer whose address the data word of a header holds,
// nil for 0.
func dataAt(vc runtime.VMCaller, addr uint64) (runtime.Value, error) {
	if addr == 0 {
		return nil, nil
	}
	if pt, ok := vc.(pointerTable); ok {
		if p, ok := pt.PointerAt(addr); ok {
			return runtime.Unwrap(p), nil
		}
	}
	return nil, fmt.Errorf("%#x is not the address of a string or a slice minigo knows", addr)
}
