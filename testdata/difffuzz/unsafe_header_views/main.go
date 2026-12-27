package main

import (
	"fmt"
	"unsafe"
)

type sh struct {
	data unsafe.Pointer
	len  int
}
type bh struct {
	data unsafe.Pointer
	len  int
	cap  int
}
type Str string

func try(name string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println(name, "PANIC", r)
		}
	}()
	f()
}

func main() {
	try("b2s", func() {
		b := []byte("hello")
		s := *(*string)(unsafe.Pointer(&b))
		fmt.Println(s, len(s), s == "hello")
		var n []byte
		fmt.Println(*(*string)(unsafe.Pointer(&n)) == "")
		fmt.Println(*(*Str)(unsafe.Pointer(&b)))
	})
	try("s2b", func() {
		s := "world"
		b := *(*[]byte)(unsafe.Pointer(&bh{data: (*sh)(unsafe.Pointer(&s)).data, len: len(s), cap: len(s)}))
		fmt.Println(string(b), len(b), cap(b))
	})
	try("sub", func() {
		s := "hello, world"
		t := s[7:]
		a, b := *(*sh)(unsafe.Pointer(&s)), *(*sh)(unsafe.Pointer(&t))
		fmt.Println(uintptr(b.data)-uintptr(a.data), b.len, a.data == nil, a.data == b.data)
		u := s[:3]
		c := *(*sh)(unsafe.Pointer(&u))
		fmt.Println(a.data == c.data, uintptr(a.data) == uintptr(c.data))
		h := sh{data: b.data, len: 3}
		fmt.Println(*(*string)(unsafe.Pointer(&h)))
		var e string
		fmt.Println((*sh)(unsafe.Pointer(&e)).data == nil)
	})
	try("slice", func() {
		b := []byte("abcdef")
		h := *(*bh)(unsafe.Pointer(&b))
		fmt.Println(h.len, h.cap >= 6)
		h.len = 2
		c := *(*[]byte)(unsafe.Pointer(&h))
		c[0] = 'X'
		fmt.Println(string(b), string(c))
	})
	try("num", func() {
		f := 1.5
		fmt.Println(*(*uint64)(unsafe.Pointer(&f)))
		u := uint64(0x4000000000000000)
		fmt.Println(*(*float64)(unsafe.Pointer(&u)))
		f3 := float32(2.5)
		fmt.Println(*(*uint32)(unsafe.Pointer(&f3)))
		i := int64(-1)
		fmt.Println(*(*uint64)(unsafe.Pointer(&i)))
	})
	try("same", func() {
		type A struct{ x, y int }
		type B struct{ p, q int }
		a := A{1, 2}
		b := *(*B)(unsafe.Pointer(&a))
		fmt.Println(b.p, b.q)
		fmt.Println(*(*int)(unsafe.Pointer(&a)))
		fmt.Println((*B)(unsafe.Pointer(&a)).q)
	})
}
