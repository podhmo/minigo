package main

import (
	"fmt"
	"unsafe"
)

func str(b []uint16) string {
	return unsafe.String((*byte)(unsafe.Pointer(&b[0])), len(b)*2)
}

func view(s string) []uint16 {
	return unsafe.Slice((*uint16)(unsafe.Pointer(unsafe.StringData(s))), len(s)/2)
}

func main() {
	b := []uint16{0xfeff, 0x3042, 0xd83d}
	s := str(b)
	fmt.Printf("%q %d\n", s, len(s))
	v := view(s)
	fmt.Println(v)
	keep := v[1:]
	b[1] = 1
	fmt.Println(len(keep), len(str(b)))
	bs := []byte("hello")
	fmt.Println(unsafe.String((*byte)(unsafe.Pointer(&bs[0])), 3), unsafe.String(&bs[1], 2))
	var np *byte
	fmt.Println(unsafe.String(np, 0) == "", unsafe.String((*byte)(nil), 0) == "")
	defer func() { fmt.Println(recover()) }()
	n := -1
	_ = unsafe.String((*byte)(unsafe.Pointer(&bs[0])), n)
}
