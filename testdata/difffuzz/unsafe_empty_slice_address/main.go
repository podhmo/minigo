package main

import (
	"fmt"
	"reflect"
	"unsafe"
)

type alloc map[unsafe.Pointer]struct{}

func (a alloc) ok(v any) bool {
	_, ok := a[reflect.ValueOf(v).UnsafePointer()]
	return ok
}

func (a alloc) mk(l, c int) []any {
	v := make([]any, l, max(l, c))
	if cap(v) > 0 {
		a[reflect.ValueOf(v).UnsafePointer()] = struct{}{}
	}
	return v
}

func main() {
	a := alloc{}
	v := a.mk(5, 0)
	fmt.Println(a.ok(v), a.ok(v[:3]), a.ok(v[1:]), a.ok(v[0:2:2]), a.ok(v[:0]))
	w := a.mk(0, 4)
	fmt.Println(a.ok(w), a.ok(w[:2]), a.ok(w[:0:4]), a.ok(a.mk(0, 0)))
	x := a.mk(2, 0)
	x[1] = struct{}{}
	for i, e := range x {
		fmt.Println(i, e == struct{}{}, e != struct{}{})
	}
	var j int
	for _, e := range x {
		if e != struct{}{} {
			x[j] = e
			j++
		}
	}
	fmt.Println(x[:j], len(a))
	s := v[2:4]
	fmt.Println(reflect.ValueOf(s).UnsafePointer() == unsafe.Pointer(&v[2]), a.ok(s))
	a[unsafe.Pointer(&v[2])] = struct{}{}
	fmt.Println(a.ok(s), a.ok(v[2:2]))
}
