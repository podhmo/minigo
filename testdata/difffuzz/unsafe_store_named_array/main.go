package main

import (
	"fmt"
	"unsafe"
)

type A [2]byte
type B [16]byte
type S struct{ x, y int }
type W struct{ a, b uint8 }
type I [2]int
type E [0]int
type F float64

func main() {
	fmt.Println(unsafe.Sizeof(A{}))
	a := A{3, 4}
	p := &a
	*(*A)(p) = A{5, 6}
	b := B{1}
	q := &b
	*(*B)(q) = B{1, 2, 15: 9}
	s := &S{1, 2}
	*(*S)(s) = S{3, 4}
	w := &W{1, 2}
	*(*W)(w) = W{3, 4}
	i := &I{1, 2}
	*(*I)(i) = I{7, 8}
	e := &E{}
	*(*E)(e) = E{}
	r := A{1, 2}
	*(*A)(unsafe.Pointer(&r)) = A{8, 9}
	*(*I)(unsafe.Pointer(i)) = I{5, 6}
	fmt.Println(r)
	fmt.Println(a, b, *s, *w, *i, *e)
}
