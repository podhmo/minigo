package main

import (
	"fmt"
	"time"
	"unsafe"
)

type In struct {
	A int
	B string
}
type in In
type Mid struct {
	In In
	C  int
}
type Out struct {
	M Mid
	D int
}
type T struct {
	When time.Time
	N    int
}
type W struct {
	S string
	N int
}

func (i *in) set() { i.A = 7; i.B = "z" }
func main() {
	o := &Out{}
	p := (*In)(unsafe.Pointer(o))
	p.A = 3
	p.B = "q"
	fmt.Println(*o)
	(*in)(unsafe.Pointer(o)).set()
	fmt.Println(*o, *(*int)(unsafe.Pointer(o)))
	t := T{N: 1}
	*(*time.Time)(unsafe.Pointer(&t)) = time.Unix(9, 0).UTC()
	fmt.Println(t.When.Unix(), t.N)
	w := &W{"a", 1}
	*(*string)(unsafe.Pointer(w)) = "b"
	q := (*string)(unsafe.Pointer(w))
	*q += "c"
	fmt.Println(*w)
	pp := &t
	fmt.Println((*T)(unsafe.Pointer(pp)) == pp, (**T)(unsafe.Pointer(&pp)) == &pp)
}
