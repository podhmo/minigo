package main

import (
	"fmt"
	"sync/atomic"
)

type w struct{ n int }

func main() {
	var u atomic.Pointer[w]
	x := &w{1}
	y := &w{2}
	fmt.Println(u.CompareAndSwap(nil, x), u.CompareAndSwap(y, x), u.CompareAndSwap(x, y), u.Load() == y)
	s := []w{{1}, {2}}
	u.Store(&s[0])
	fmt.Println(u.CompareAndSwap(&s[1], x), u.CompareAndSwap(&s[0], x))
	var v atomic.Value
	v.Store(3)
	fmt.Println(v.CompareAndSwap(3, 4), v.CompareAndSwap(3, 5), v.Load())
	v2 := atomic.Value{}
	v2.Store(&s[0])
	fmt.Println(v2.CompareAndSwap(&s[0], x), v2.Load() == any(x))
}
