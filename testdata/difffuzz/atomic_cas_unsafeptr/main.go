package main

import (
	"fmt"
	"sync/atomic"
	"unsafe"
)

type w struct{ n int }
type h struct{ p unsafe.Pointer }

func (m *h) init(n int) *w {
	if p := atomic.LoadPointer(&m.p); p != nil {
		return (*w)(p)
	}
	x := &w{n}
	atomic.CompareAndSwapPointer(&m.p, nil, unsafe.Pointer(x))
	return (*w)(atomic.LoadPointer(&m.p))
}

type info struct {
	a    int
	nilm h
}

func main() {
	var a h
	fmt.Println(a.init(1).n, a.init(2).n)
	i := &info{}
	fmt.Println(i.nilm.init(3).n, i.nilm.init(4).n)
	var q unsafe.Pointer
	fmt.Println(atomic.CompareAndSwapPointer(&q, nil, unsafe.Pointer(i)), q == unsafe.Pointer(i))
	fmt.Println(atomic.CompareAndSwapPointer(&q, unsafe.Pointer(i), nil), q == nil)
	old := atomic.SwapPointer(&q, unsafe.Pointer(i))
	fmt.Println(old == nil, (*info)(q) == i)
}
