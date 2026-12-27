// A pointer to an array over the elements of a slice shares them.
package main

import (
	"fmt"
	"unsafe"
)

func main() {
	b := [8]byte{1, 2, 3}
	s := b[:]
	q := (*[4]byte)(unsafe.Pointer(&s[2]))
	fmt.Println(*q)
	q[0] = 9
	fmt.Println(b)
	type id [8]byte
	r := (*id)(unsafe.Pointer(&b))
	r[1] = 7
	fmt.Println(b)
}
