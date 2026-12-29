package main

import (
	"fmt"
	"unsafe"
)

type iface struct {
	itab unsafe.Pointer
	word unsafe.Pointer
}
type V interface{ S() string }
type N float64
type P struct{ a int }

func (n N) S() string  { return fmt.Sprint("N", float64(n)) }
func (p *P) S() string { return fmt.Sprint("P", p.a) }

type alloc struct {
	s  V
	sp *iface
	fs []float64
}

func (al *alloc) get(f float64) V {
	al.fs = append(al.fs, f)
	al.sp.word = unsafe.Pointer(&al.fs[len(al.fs)-1])
	return al.s
}

func main() {
	al := &alloc{}
	al.s = N(0)
	al.sp = (*iface)(unsafe.Pointer(&al.s))
	a, b := al.get(1.5), al.get(2)
	fmt.Println(a, b, a.S(), b.S(), al.s)
	fmt.Printf("%T %T\n", a, b)
	_, ok := a.(N)
	fmt.Println(ok, *(*N)(al.sp.word))
	var other V = &P{3}
	op := (*iface)(unsafe.Pointer(&other))
	fmt.Println(op.itab != al.sp.itab, (*P)(op.word).a)
	x := P{4}
	op.word = unsafe.Pointer(&x)
	x.a = 5
	fmt.Println(other.S(), other == V(&x), any(other) == any(&x), other.(*P) == &x)
	*op = *al.sp
	fmt.Println(other)
}
