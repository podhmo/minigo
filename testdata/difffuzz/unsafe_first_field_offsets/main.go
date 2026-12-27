package main

import (
	"fmt"
	"unsafe"
)

type st struct{ x *int }
type M struct {
	s st
	A *int32
	B string
	C []int
	D int8
}

func at(p unsafe.Pointer, off uintptr) unsafe.Pointer { return unsafe.Pointer(uintptr(p) + off) }
func main() {
	n := int32(4)
	m := &M{A: &n, B: "b", C: []int{1}, D: 3}
	p := unsafe.Pointer((*st)(unsafe.Pointer(m)))
	fmt.Println(**(**int32)(at(p, unsafe.Offsetof(m.A))), *(*string)(at(p, unsafe.Offsetof(m.B))), *(*[]int)(at(p, unsafe.Offsetof(m.C))), *(*int8)(at(p, unsafe.Offsetof(m.D))))
	*(*string)(at(p, unsafe.Offsetof(m.B))) = "zz"
	*(**int32)(at(p, unsafe.Offsetof(m.A))) = nil
	fmt.Println(m.B, m.A == nil)
	fmt.Println(*(*unsafe.Pointer)(at(p, unsafe.Offsetof(m.A))) == nil)
	*(*unsafe.Pointer)(at(p, unsafe.Offsetof(m.A))) = unsafe.Pointer(&n)
	fmt.Println(*m.A, *(*unsafe.Pointer)(at(p, unsafe.Offsetof(m.A))) == unsafe.Pointer(&n))
}
