package main

import (
	"fmt"
	"reflect"
	"unsafe"
)

// protobuf reads a field through a pointer of another type: a pointer, map or
// interface as an unsafe.Pointer, a *Enum as a *int32, a []*T as a slice of
// structs of a pointer, a []Enum as a []int32.

type pointer struct{ p unsafe.Pointer }

func (p pointer) Elem() pointer           { return pointer{p: *(*unsafe.Pointer)(p.p)} }
func (p pointer) IsNil() bool             { return p.p == nil }
func (p pointer) Apply(f uintptr) pointer { return pointer{p: unsafe.Pointer(uintptr(p.p) + f)} }
func (p pointer) PointerSlice() []pointer { return *(*[]pointer)(p.p) }
func (p pointer) AppendPointerSlice(v pointer) {
	*(*[]pointer)(p.p) = append(*(*[]pointer)(p.p), v)
}
func (p pointer) SetPointer(v pointer)                   { *(*unsafe.Pointer)(p.p) = (unsafe.Pointer)(v.p) }
func (p pointer) Int32Ptr() **int32                      { return (**int32)(p.p) }
func (p pointer) Int32Slice() *[]int32                   { return (*[]int32)(p.p) }
func (p pointer) AsValueOf(t reflect.Type) reflect.Value { return reflect.NewAt(t, p.p) }

type Label int32
type isKind interface{ isKind() }
type KA struct{ A int }

func (*KA) isKind() {}

type Msg struct {
	X    int
	M    map[string]string
	I    isKind
	L    *Label
	C    *Msg
	Cs   []*Msg
	S    []Label
	Name string
}

func at(m *Msg, f string) pointer {
	sf, _ := reflect.TypeOf(*m).FieldByName(f)
	return pointer{unsafe.Pointer(m)}.Apply(sf.Offset)
}

func main() {
	l := Label(3)
	e := &Msg{}
	m := &Msg{M: map[string]string{"a": "b"}, I: &KA{1}, L: &l, C: e, Cs: []*Msg{e, {Name: "x"}}, S: []Label{1, 2}}
	for _, f := range []string{"M", "I", "L", "C"} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					fmt.Println(f, r)
				}
			}()
			fmt.Println(f, at(e, f).Elem().IsNil(), at(m, f).Elem().IsNil())
		}()
	}
	vp := at(e, "L").Int32Ptr()
	fmt.Println(*vp == nil)
	*vp = new(int32)
	**vp = 7
	fmt.Println(*e.L, **at(m, "L").Int32Ptr())
	s := at(m, "Cs").PointerSlice()
	fmt.Println(len(s), s[0].p == unsafe.Pointer(e), (*Msg)(s[1].p).Name, len(at(e, "Cs").PointerSlice()))
	for _, q := range s {
		fmt.Println(q.IsNil(), q.AsValueOf(reflect.TypeOf(Msg{})).Interface().(*Msg).Name)
	}
	at(m, "Cs").AppendPointerSlice(pointer{unsafe.Pointer(&Msg{Name: "new"})})
	fmt.Println(len(m.Cs), m.Cs[2].Name)
	at(m, "C").SetPointer(pointer{unsafe.Pointer(&Msg{Name: "set"})})
	fmt.Println(m.C.Name)
	is := at(m, "S").Int32Slice()
	*is = append(*is, 9)
	fmt.Println(m.S, *is)
}

func init() {
	// a store into an element of the view reaches the slice
	e := &Msg{Name: "a"}
	m := &Msg{Cs: []*Msg{e, e, e}}
	s := at(m, "Cs").PointerSlice()
	s[1] = pointer{unsafe.Pointer(&Msg{Name: "b"})}
	fmt.Println(m.Cs[0].Name, m.Cs[1].Name, len(s), cap(s))
	copy(s[2:], []pointer{{unsafe.Pointer(&Msg{Name: "c"})}})
	fmt.Println(m.Cs[2].Name)
	for i := range s {
		s[i], s[0] = s[0], s[i]
	}
	fmt.Println(m.Cs[0].Name, m.Cs[1] == nil)
	p := &s[1]
	*p = pointer{unsafe.Pointer(e)}
	fmt.Println(m.Cs[1].Name)
}
