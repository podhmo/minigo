// Pointers to an array made from a slice are equal when they point to the same place.
package main

import (
	"fmt"
	"unsafe"
)

func main() {
	s := []byte{1, 2, 3, 4}
	p := (*[2]byte)(unsafe.Pointer(&s[1]))
	q := (*[2]byte)(unsafe.Pointer(&s[1]))
	r := (*[2]byte)(unsafe.Pointer(&s[2]))
	m := map[*[2]byte]int{p: 1}
	m[q]++
	fmt.Println(p == q, p == r, m[q], len(m), any(p) == any(q))
	a := (*[2]byte)(s[1:])
	b := (*[2]byte)(s[1:3])
	fmt.Println(a == b, a == p, map[*[2]byte]bool{a: true}[b])
	fmt.Println(unsafe.Pointer(p) == unsafe.Pointer(&s[1]))
}
func init() {
	a := [3]int{1, 2, 3}
	p := &a
	q := (*[3]int)(a[:])
	h := (*[2]int)(a[:2])
	m := map[any]string{p: "p", h: "h", &a[0]: "e"}
	fmt.Println(p == q, m[q], m[h], m[&a[0]], len(m), any(p) == any(h), any(h) == any(&a[0]))
	*q = [3]int{4, 5, 6}
	fmt.Println(m[p], a)
	b := a
	fmt.Println(&b == p, m[&b] == "")
	type K struct{ p *[3]int }
	fmt.Println(map[K]int{{p}: 7}[K{q}], K{p} == K{q})
	var x any = [2]int{1, 2}
	px := &x
	mx := map[*any]int{px: 1}
	x = 3
	fmt.Println(mx[&x])
	x = [2]int{3, 4}
	fmt.Println(mx[&x])
	u := map[unsafe.Pointer]int{unsafe.Pointer(p): 9}
	fmt.Println(u[unsafe.Pointer(&a[0])], u[unsafe.Pointer(q)])
}
