package main

import (
	"fmt"
	"sync/atomic"
	"unsafe"
)

type w struct{ n int }
type h struct {
	p unsafe.Pointer
	q *w
}

func main() {
	a := &h{}
	x := &w{1}
	fmt.Println(atomic.CompareAndSwapPointer(&a.p, nil, unsafe.Pointer(x)), a.p != nil)
	fmt.Println(atomic.CompareAndSwapPointer((*unsafe.Pointer)(unsafe.Pointer(&a.q)), nil, unsafe.Pointer(x)), a.q != nil)
	fmt.Println(atomic.LoadPointer(&a.p) == unsafe.Pointer(x))
	var b h
	atomic.StorePointer(&b.p, unsafe.Pointer(x))
	fmt.Println(b.p == unsafe.Pointer(x))
}
func init() {
	s := []w{{1}, {2}}
	t := struct{ a, b w }{}
	var p unsafe.Pointer = unsafe.Pointer(&s[1])
	fmt.Println(atomic.CompareAndSwapPointer(&p, unsafe.Pointer(&s[0]), nil), atomic.CompareAndSwapPointer(&p, unsafe.Pointer(&s[1]), unsafe.Pointer(&t.b)), atomic.CompareAndSwapPointer(&p, unsafe.Pointer(&t.b), nil), p == nil)
	var u atomic.Pointer[w]
	fmt.Println(u.CompareAndSwap(nil, &s[0]), u.CompareAndSwap(&s[0], &t.b), u.CompareAndSwap(&t.a, nil), u.Load() == &t.b, u.CompareAndSwap(&t.b, nil), u.Load() == nil)
}
