package main

import (
	"fmt"
	"unsafe"
)

func put(d []byte, val uint32) {
	b := (*[4]byte)(unsafe.Pointer(&val))
	d[0], d[1], d[2], d[3] = b[3], b[2], b[1], b[0]
}

func put64(d []byte, f func() int64) {
	n := f()
	b := (*[8]byte)(unsafe.Pointer(&n))
	for i := range d {
		d[i] = b[7-i]
	}
}

func f64(f float64) uint16 {
	w := (*[4]uint16)(unsafe.Pointer(&f))
	return w[3]
}

func main() {
	d := make([]byte, 8)
	put(d, 0xCAFEBABE)
	fmt.Println(d)
	put64(d, func() int64 { return -2 })
	fmt.Println(d, f64(1))
}
