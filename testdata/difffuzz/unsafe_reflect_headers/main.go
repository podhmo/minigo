package main

import (
	"fmt"
	"reflect"
	"runtime"
	"unsafe"
)

// The conversions of valyala/fasttemplate and others: a pointer to a string or a slice kept as a
// pointer to its header, whose fields are stored one by one.
func s2b(s string) (b []byte) {
	sh := (*reflect.StringHeader)(unsafe.Pointer(&s))
	bh := (*reflect.SliceHeader)(unsafe.Pointer(&b))
	bh.Data = sh.Data
	bh.Cap = sh.Len
	bh.Len = sh.Len
	return b
}

func lenFirst(s string) (b []byte) {
	bh := (*reflect.SliceHeader)(unsafe.Pointer(&b))
	bh.Len = len(s)
	bh.Cap = len(s)
	bh.Data = (*reflect.StringHeader)(unsafe.Pointer(&s)).Data
	runtime.KeepAlive(s)
	return b
}

func b2s(b []byte) (s string) {
	bh := (*reflect.SliceHeader)(unsafe.Pointer(&b))
	sh := (*reflect.StringHeader)(unsafe.Pointer(&s))
	sh.Data, sh.Len = bh.Data, bh.Len
	return s
}

func literal(s string) []byte {
	sh := (*reflect.StringHeader)(unsafe.Pointer(&s))
	bh := reflect.SliceHeader{Data: sh.Data, Len: sh.Len, Cap: sh.Len}
	return *(*[]byte)(unsafe.Pointer(&bh))
}

func literalString(b []byte) string {
	bh := (*reflect.SliceHeader)(unsafe.Pointer(&b))
	h := &reflect.StringHeader{Data: bh.Data, Len: bh.Len}
	return *(*string)(unsafe.Pointer(h))
}

func viaHeader(b []byte) string {
	return *(*string)(unsafe.Pointer((*reflect.SliceHeader)(unsafe.Pointer(&b))))
}

type name string

type holder struct {
	n    int
	text name
	nums []int
}

func shrink(h *reflect.SliceHeader, n int) { h.Len = n }

func main() {
	for _, s := range []string{"", "h", "hello, world", "hello"[1:3]} {
		b := s2b(s)
		fmt.Println(string(b), len(b), string(lenFirst(s)), len(literal(s)), b2s([]byte(s)), literalString([]byte(s)), viaHeader([]byte(s)))
	}
	b := s2b("cap")
	fmt.Println(cap(b), b2s(nil) == "", s2b("") == nil)

	x := []byte("abcdef")
	fmt.Println(b2s(x[1:4]), literalString(x[2:]))

	h := &holder{text: "text", nums: []int{1, 2, 3, 4}}
	nh := (*reflect.SliceHeader)(unsafe.Pointer(&h.nums))
	shrink(nh, 2)
	fmt.Println(h.nums, len(h.nums), cap(h.nums), nh.Len, nh.Cap)
	nh.Len = 4
	h.nums[3] = 9
	fmt.Println(h.nums)
	h.nums = h.nums[1:3:3]
	fmt.Println(nh.Len, nh.Cap)
	th := (*reflect.StringHeader)(unsafe.Pointer(&h.text))
	th.Len = 2
	fmt.Println(h.text, th.Len)

	// two slices of one array
	var y []int
	yh := (*reflect.SliceHeader)(unsafe.Pointer(&y))
	yh.Data = nh.Data
	yh.Len = 1
	yh.Cap = 2
	y[0] = 7
	fmt.Println(y, h.nums, yh.Data == nh.Data)

	var zero reflect.SliceHeader
	zero.Len = 3
	fmt.Printf("%T %+v %T\n", zero, zero, nh)
	fmt.Println(unsafe.Sizeof(zero), unsafe.Sizeof(reflect.StringHeader{}))
}
