// Package main holds reads of a variable as another type that minigo refuses.
package main

import "unsafe"

type header struct {
	data unsafe.Pointer
	len  int
}

func BytesAsString()  { b := []byte("abc"); p := (*string)(unsafe.Pointer(&b)); println(*p) }
func StringAsHeader() { s := "abc"; p := (*header)(unsafe.Pointer(&s)); p.len = 1; println(s) }
func IntAsFloat()     { n := 1; p := (*float64)(unsafe.Pointer(&n)); *p = 2; println(n) }
func PastTheEnd()     { n := int32(1); println(*(*int64)(unsafe.Pointer(&n))) }
func LongerHeader() {
	s := "abc"
	h := *(*header)(unsafe.Pointer(&s))
	h.len = 100
	println(*(*string)(unsafe.Pointer(&h)))
}

func main() {}
