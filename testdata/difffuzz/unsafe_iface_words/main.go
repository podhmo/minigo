package main

import (
	"fmt"
	"reflect"
	"unsafe"
)

type ifaceHeader struct {
	_    [0]any
	Type unsafe.Pointer
	Data unsafe.Pointer
}
type unsafeIntf struct{ typ, ptr unsafe.Pointer }
type P struct{ A, B int }
type My string

func typeOf(t any) unsafe.Pointer { return (*ifaceHeader)(unsafe.Pointer(&t)).Type }

var intType = typeOf(0)

type value struct{ typ, ptr unsafe.Pointer }

func of(v any) value {
	p := (*ifaceHeader)(unsafe.Pointer(&v))
	return value{p.Type, p.Data}
}
func (v value) get() (x any) {
	*(*ifaceHeader)(unsafe.Pointer(&x)) = ifaceHeader{Type: v.typ, Data: v.ptr}
	return x
}
func id(t reflect.Type) unsafe.Pointer { return (*[2]unsafe.Pointer)(unsafe.Pointer(&t))[1] }
func id2(t reflect.Type) uintptr       { return uintptr((*unsafeIntf)(unsafe.Pointer(&t)).ptr) }

func main() {
	fmt.Println(typeOf(nil) == nil, typeOf(1) == intType, typeOf("a") == intType, typeOf("a") == typeOf("b"), typeOf(My("a")) == typeOf("a"))
	fmt.Println(typeOf(P{}) == typeOf(P{1, 2}), typeOf(&P{}) == typeOf(P{}), typeOf([]int{}) == typeOf([]int(nil)))
	p := &P{1, 2}
	q := (*P)(of(p).ptr)
	q.A = 9
	fmt.Println(*p, q == p, *(*int)(of(p).ptr), *(*P)(of(*p).ptr), *(*string)(of("xyz").ptr))
	for _, x := range []any{nil, 1, "s", My("m"), P{3, 4}, []int{1}, map[string]int{"a": 1}, (*P)(nil), 2.5, true, error(nil), fmt.Errorf("e"), reflect.TypeOf(1), [2]int{1, 2}} {
		y := of(x).get()
		fmt.Printf("%T %v\n", y, y)
	}
	fmt.Println(of(p).get().(*P) == p)
	m := map[unsafe.Pointer]string{id(reflect.TypeOf(1)): "int", id(reflect.TypeOf("")): "string"}
	fmt.Println(m[id(reflect.TypeOf(5))], m[id(reflect.TypeOf("z"))], len(m), id2(reflect.TypeOf(1)) == id2(reflect.TypeOf(7)), id2(reflect.TypeOf(1)) == id2(reflect.TypeOf("")))
}
