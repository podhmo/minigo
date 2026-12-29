package main

import (
	"fmt"
	"unsafe"
)

func b2i(b bool) int { return int(*(*uint8)(unsafe.Pointer(&b))) }

func main() {
	fmt.Println(b2i(true), b2i(false))
	x := []byte{0, 1}
	fmt.Println(*(*bool)(unsafe.Pointer(&x[1])))
	u := uint32(0xfffffff0)
	fmt.Println(*(*int32)(unsafe.Pointer(&u)), *(*int8)(unsafe.Pointer(&u)))
	t := (*bool)(unsafe.Pointer(&x[0]))
	*t = true
	fmt.Println(x, *t)
	ok := false
	*(*uint8)(unsafe.Pointer(&ok)) = 1
	fmt.Println(ok)
}
