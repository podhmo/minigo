// reflect.Value.UnsafePointer tells maps, channels, functions and slices apart.
package main

import (
	"fmt"
	"reflect"
	"unsafe"
)

type visit struct{ a, b unsafe.Pointer }

func main() {
	m := map[string]any{"a": 1}
	n := m
	o := map[string]any{"a": 1}
	p, q, r := reflect.ValueOf(m).UnsafePointer(), reflect.ValueOf(n).UnsafePointer(), reflect.ValueOf(o).UnsafePointer()
	fmt.Println(p == q, p == r, p == nil)
	var v visit
	v.a, v.b = p, r
	fmt.Println(v.a == q, v.b == q, v.a != nil)
	s := &v
	s.a, s.b = q, q
	fmt.Println(*s == visit{p, p}, *s == visit{p, r})
	seen := map[visit]bool{{p, r}: true}
	fmt.Println(seen[visit{q, r}], seen[visit{q, q}])
	var e map[string]any
	v.a = reflect.ValueOf(e).UnsafePointer()
	fmt.Println(v.a == nil)
	x := []int{1, 2}
	v.a = reflect.ValueOf(x).UnsafePointer()
	fmt.Println(v.a == unsafe.Pointer(&x[0]), *(*int)(v.a))
	f := func() {}
	v.a = reflect.ValueOf(f).UnsafePointer()
	c := make(chan int)
	v.b = reflect.ValueOf(c).UnsafePointer()
	fmt.Println(v.a != nil, v.b == reflect.ValueOf(c).UnsafePointer())
	k := 3
	v.a = reflect.ValueOf(&k).UnsafePointer()
	*(*int)(v.a) = 5
	fmt.Println(k, v.a == unsafe.Pointer(&k), uintptr(v.a) == reflect.ValueOf(&k).Pointer(), uintptr(p) == reflect.ValueOf(m).Pointer())
	var i any = p
	_, ok := i.(unsafe.Pointer)
	fmt.Printf("%v %T\n", ok, i)
}
