package main

import (
	"fmt"
	"unsafe"
)

type sliceHeader struct {
	Data unsafe.Pointer
	Len  int
	Cap  int
}
type eface struct{ rtype, data unsafe.Pointer }

func unpack(obj interface{}) *eface { return (*eface)(unsafe.Pointer(&obj)) }
func isNil(p unsafe.Pointer) bool {
	if p == nil {
		return true
	}
	return (*sliceHeader)(p).Data == nil
}

func main() {
	var n []int
	var nb []byte
	fmt.Println(isNil(unsafe.Pointer(&n)), isNil(unsafe.Pointer(&nb)))
	e := []int{}
	eb := []byte{}
	fmt.Println(isNil(unsafe.Pointer(&e)), isNil(unsafe.Pointer(&eb)))
	f := []int{1}
	fmt.Println(isNil(unsafe.Pointer(&f)), (*sliceHeader)(unsafe.Pointer(&f)).Len)
	fmt.Println(isNil(unpack([]int{}).data), isNil(unpack([]byte{}).data), isNil(unpack([]int{1}).data))
	z := f[:0]
	fmt.Println(isNil(unsafe.Pointer(&z)))
	y := make([]string, 0)
	fmt.Println(isNil(unsafe.Pointer(&y)))
	fmt.Println(unsafe.SliceData(e) == nil, unsafe.SliceData(n) == nil, unsafe.SliceData(z) == nil)
	s := ""
	fmt.Println((*sliceHeader)(unsafe.Pointer(&y)).Data != nil, len(s))
	w := unsafe.Slice(unsafe.SliceData(e), 0)
	fmt.Println(w == nil, len(w), cap(w), string(unsafe.Slice(unsafe.StringData(s), 0)) == "", unsafe.String(unsafe.SliceData(eb), 0) == "")
	b2 := *(*[]byte)(unsafe.Pointer(&sliceHeader{unsafe.Pointer(unsafe.SliceData(eb)), 0, 0}))
	fmt.Println(b2 == nil, len(b2), *(*string)(unsafe.Pointer(&eb)) == "")
	fmt.Println(append(w, 4), append(b2, 1))
	conversions()
}

func conversions() {
	f := []byte("abc")
	z := f[:0]
	p := unsafe.Pointer(unsafe.SliceData(z))
	fmt.Println(p == nil, *(*byte)(p))
	q := (*uint8)(p)
	fmt.Println(*q, unsafe.String(unsafe.SliceData(z), 2))
	e := []byte{}
	r := unsafe.Pointer(unsafe.SliceData(e))
	fmt.Println(r == nil, string(unsafe.Slice((*byte)(r), 0)))
	fmt.Println(unsafe.String((*byte)(r), 0) == "")
	i := []int32{}
	k := (*int32)(unsafe.Pointer(unsafe.SliceData(i)))
	fmt.Println(k == nil, len(unsafe.Slice(k, 0)))
}
