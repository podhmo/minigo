package main

import (
	"fmt"
	"reflect"
	"unsafe"
)

type in struct {
	X, Y int8
	S    string
}
type T struct {
	A int
	B string
	C bool
	D []int
	E in
	F *int
	G float64
	H [3]uint16
}

type info struct {
	name string
	off  uintptr
	get  func(addr, off uintptr) any
}

func main() {
	n := 7
	v := T{1, "two", true, []int{3}, in{4, 5, "six"}, &n, 1.5, [3]uint16{7, 8, 9}}
	rv := reflect.ValueOf(&v).Elem()
	addr := rv.UnsafeAddr()
	rt := rv.Type()
	fs := []info{}
	for i := range rt.NumField() {
		f := rt.Field(i)
		x := info{name: f.Name, off: f.Offset}
		switch f.Type.Kind() {
		case reflect.Int:
			x.get = func(a, o uintptr) any { return *(*int)(unsafe.Pointer(a + o)) }
		case reflect.String:
			x.get = func(a, o uintptr) any { return *(*string)(unsafe.Pointer(a + o)) }
		case reflect.Bool:
			x.get = func(a, o uintptr) any { return *(*bool)(unsafe.Pointer(a + o)) }
		case reflect.Slice:
			x.get = func(a, o uintptr) any { return *(*[]int)(unsafe.Pointer(a + o)) }
		case reflect.Struct:
			x.get = func(a, o uintptr) any { return *(*int8)(unsafe.Pointer(a + o + 1)) }
		case reflect.Pointer:
			x.get = func(a, o uintptr) any { return **(**int)(unsafe.Pointer(a + o)) }
		case reflect.Float64:
			x.get = func(a, o uintptr) any { return *(*float64)(unsafe.Pointer(a + o)) }
		case reflect.Array:
			x.get = func(a, o uintptr) any { return *(*uint16)(unsafe.Pointer(a + o + 6 - 2)) }
		}
		fs = append(fs, x)
	}
	_ = rv.Field(1).UnsafeAddr()
	_ = rv.Field(2).UnsafeAddr()
	for _, f := range fs {
		fmt.Println(f.name, f.off, f.get(addr, f.off))
	}
	*(*int)(unsafe.Pointer(addr + fs[0].off)) = 42
	p := reflect.ValueOf(&v).Pointer()
	*(*string)(unsafe.Pointer(p + fs[1].off)) = "changed"
	fmt.Println(v.A, v.B, unsafe.Pointer(addr-addr) == nil, uintptr(unsafe.Pointer(addr+1000-1000)) == addr)
	type addrT uintptr
	q := addrT(addr)
	fmt.Println(*(*int8)(unsafe.Pointer(uintptr(q) + fs[4].off)))
}
