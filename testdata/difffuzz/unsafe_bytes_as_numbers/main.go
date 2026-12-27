// Reads of bytes as arrays and structs of numbers, through unsafe.Pointer.
package main

import (
	"fmt"
	"unsafe"
)

type pair struct {
	a uint16
	b uint32
	c [2]int8
}

type word uint64

func main() {
	var b [24]byte
	for i := range b {
		b[i] = byte(0xf0 + i)
	}
	p := unsafe.Pointer(&b)
	fmt.Printf("%x\n", *(*[3]uint64)(p))
	fmt.Printf("%x\n", *(*[2][2]uint32)(p))
	fmt.Printf("%+v\n", *(*pair)(p))
	fmt.Printf("%x\n", *(*[2]pair)(p))
	w := *(*[2]word)(unsafe.Pointer(&b[8]))
	fmt.Printf("%T %x\n", w, w)

	s := b[4:]
	fmt.Printf("%x\n", *(*[2]uint16)(unsafe.Pointer(&s[1])))
	for _, x := range (*[3]uint64)(p) {
		fmt.Printf("%x ", x)
	}
	fmt.Println()

	n := *(*[2]uint32)(p)
	b[0] = 1
	n[1] = 7
	fmt.Printf("%x %x\n", n, b[:8])

	// an array inside a slice is shared, not copied
	q := (*[4]byte)(unsafe.Pointer(&s[2]))
	q[0] = 9
	fmt.Println(*q, s[:4])
	type id [24]byte
	(*id)(p)[1] = 7
	fmt.Println(b[:4])
}
