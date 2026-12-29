package main

import (
	"fmt"
	"reflect"
	"unsafe"
)

type P struct{ x int }

func main() {
	s := []any{1, 2, 3}
	m := map[*any]int{&s[0]: 1}
	u := map[unsafe.Pointer]int{unsafe.Pointer(&s[0]): 1}
	r := map[unsafe.Pointer]int{reflect.ValueOf(s).UnsafePointer(): 1}
	p := &s[0]
	fmt.Println(m[&s[0]], u[unsafe.Pointer(&s[0])], r[reflect.ValueOf(s).UnsafePointer()])
	for _, v := range []any{struct{}{}, P{1}, &P{2}, []int{1}, [2]int{1, 2}, nil, "x", map[int]int{}} {
		s[0] = v
		fmt.Println(m[&s[0]], u[unsafe.Pointer(&s[0])], r[reflect.ValueOf(s).UnsafePointer()], p == &s[0], m[p])
	}
	var x any = 1
	xm := map[*any]bool{&x: true}
	x = P{3}
	fmt.Println(xm[&x])
	type T struct{ f any }
	t := &T{}
	tm := map[*any]bool{&t.f: true}
	t.f = P{4}
	fmt.Println(tm[&t.f])
	ps := []P{{1}, {2}}
	pm := map[*P]int{&ps[0]: 1, &ps[1]: 2}
	ps[0] = P{5}
	fmt.Println(pm[&ps[0]], pm[&ps[1]])
	q := &ps[1]
	ps[1].x = 9
	fmt.Println(pm[q], q.x)
	as := [][2]int{{1, 2}}
	am := map[*[2]int]int{&as[0]: 1}
	as[0] = [2]int{3, 4}
	fmt.Println(am[&as[0]])
}
