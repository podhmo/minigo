// %p and %v print the address that reflect's Pointer reports.
package main

import (
	"fmt"
	"reflect"
	"unsafe"
)

func f() {}

type T struct {
	c chan int
	f func()
	m map[string]int
	s []int
	p *int
}

func main() {
	n := 1
	t := T{make(chan int), func() { n++ }, map[string]int{}, []int{1}, &n}
	v := reflect.ValueOf(t)
	for i := 0; i < v.NumField(); i++ {
		x := v.Field(i)
		a := fmt.Sprintf("%#x", x.Pointer())
		fmt.Println(i, a == fmt.Sprintf("%p", []any{t.c, t.f, t.m, t.s, t.p}[i]))
	}
	fmt.Println(fmt.Sprintf("%p", f) == fmt.Sprintf("%#x", reflect.ValueOf(f).Pointer()), fmt.Sprintf("%p", t.c) == fmt.Sprintf("%#x", reflect.ValueOf(t.c).Pointer()))
	pc := &t.c
	fmt.Println(fmt.Sprintf("%p", pc) == fmt.Sprintf("%#x", uintptr(unsafe.Pointer(pc))))
}
