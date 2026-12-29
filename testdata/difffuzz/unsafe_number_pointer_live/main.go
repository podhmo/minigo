package main

import (
	"fmt"
	"unsafe"
)

func main() {
	x := uint32(0x01020304)
	p := (*uint8)(unsafe.Pointer(&x))
	fmt.Println(*p)
	i := int32(-1)
	q := (*uint32)(unsafe.Pointer(&i))
	fmt.Println(*q)
	*q = 5
	fmt.Println(i)
	*q = 0xffffffff
	fmt.Println(i, *q)
	*p = 9
	fmt.Println(x)
}

type S struct {
	a uint8
	n uint32
	f float32
}
type W uint16

func init() {
	s := S{n: 0x04030201, f: 1}
	p := (*[4]byte)(unsafe.Pointer(&s.n))[0]
	fmt.Println(p)
	q := (*uint16)(unsafe.Pointer(&s.n))
	*q = 0xffff
	fmt.Printf("%x %T\n", s.n, s.n)
	b := (*uint32)(unsafe.Pointer(&s.f))
	*b |= 1 << 31
	fmt.Println(s.f, *b>>31)
	u := []uint16{1, 2, 3, 4}
	r := (*uint32)(unsafe.Pointer(&u[1]))
	*r += 1 << 16
	fmt.Println(u, *r)
	w := W(300)
	x := (*uint8)(unsafe.Pointer(&w))
	*x = 1
	fmt.Printf("%T %v\n", w, w)
	i := 5
	y := (*uint8)(unsafe.Pointer(&i))
	*y++
	fmt.Println(i, *y)
	var i8 int8 = -1
	z := (*uint8)(unsafe.Pointer(&i8))
	fmt.Println(*z)
	fl := 1.0
	fb := (*uint64)(unsafe.Pointer(&fl))
	*fb |= 1 << 63
	fmt.Println(fl, *fb)
	t := true
	tb := (*uint8)(unsafe.Pointer(&t))
	fmt.Println(*tb, *(*uint8)(unsafe.Pointer(&t)))
}
