// The capacity in a slice header over the bytes of a string.
package main

import (
	"fmt"
	"reflect"
	"unsafe"
)

func main() {
	s := "abc"
	var b []byte
	h := (*reflect.SliceHeader)(unsafe.Pointer(&b))
	h.Data = (*reflect.StringHeader)(unsafe.Pointer(&s)).Data
	h.Len = 1
	h.Cap = 3
	fmt.Println(len(b), cap(b), string(b), string(b[:3]))
	c := unsafe.Slice(unsafe.StringData(s), 3)[:1]
	fmt.Println(len(c), cap(c), string(c[:3]))
}
