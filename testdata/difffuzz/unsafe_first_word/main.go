package main

import (
	"fmt"
	"unsafe"
)

func first(p unsafe.Pointer) unsafe.Pointer { return *(*unsafe.Pointer)(p) }
func main() {
	var n []int64
	e := []int64{}
	s := []int64{5, 6}
	str := "abc"
	x := 3
	q := &x
	fmt.Println(first(unsafe.Pointer(&n)) == nil, first(unsafe.Pointer(&e)) == nil, *(*int64)(first(unsafe.Pointer(&s))), first(unsafe.Pointer(&s)) == unsafe.Pointer(&s[0]), *(*byte)(first(unsafe.Pointer(&str))), first(unsafe.Pointer(&q)) == unsafe.Pointer(q))
}
