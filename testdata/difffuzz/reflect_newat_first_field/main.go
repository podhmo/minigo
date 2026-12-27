package main

import (
	"fmt"
	"reflect"
	"unsafe"
)

type st struct{ x *int }
type M struct {
	s st
	A int
}

func main() {
	m := &M{A: 1}
	p := unsafe.Pointer((*st)(unsafe.Pointer(m)))
	v := reflect.NewAt(reflect.TypeOf(M{}), p).Interface().(*M)
	v.A = 5
	fmt.Println(m.A, v == m)
	m2 := &M{A: 2}
	q := reflect.NewAt(reflect.TypeOf(M{}), unsafe.Pointer(&m2.s)).Interface().(*M)
	q.A++
	fmt.Println(m2.A, q == m2)
	var m3 M
	r := reflect.NewAt(reflect.TypeOf(M{}), unsafe.Pointer(&m3.s)).Interface().(*M)
	r.A++
	fmt.Println(m3.A, r == &m3, (*st)(unsafe.Pointer(m2)) == &m2.s)
}
