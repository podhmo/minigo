package main

import (
	"fmt"
	"unsafe"
)

type V interface{ S() string }
type P struct{ a int }

func (p *P) S() string { return "" }

func main() {
	x := P{4}
	u := unsafe.Pointer(&x)
	p := (*P)(u)
	fmt.Println(p == &x, any(p) == any(&x), V(p) == V(&x))
	x.a = 5
	var y V = &x
	fmt.Println(p == &x, any(p) == any(&x), V(p) == V(&x), y == V(p))
}

type E struct{ v any }

func init() {
	x := P{4}
	p := (*P)(unsafe.Pointer(&x))
	m := map[any]int{&x: 1}
	fmt.Println(m[p], m[V(p)])
	m[p] = 2
	fmt.Println(len(m), m[&x])
	fmt.Println(E{p} == E{&x}, [1]any{p} == [1]any{&x})
	switch any(p) {
	case any(&x):
		fmt.Println("same")
	default:
		fmt.Println("other")
	}
	var i int
	q := (*int)(unsafe.Pointer(&i))
	fmt.Println(any(q) == any(&i), any(q) == any(p))
	type I int
	r := (*I)(&i)
	fmt.Println(any(r) == any(&i), r == (*I)(q))
	mp := map[*P]int{&x: 1}
	fmt.Println(mp[p])
}
