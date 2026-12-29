package main

import (
	"fmt"
	"reflect"
	"unsafe"
)

type empty struct{}
type none [0]int
type root struct {
	empty
	name string
	mid  none
	n    int
}

func main() {
	r := &root{name: "a", n: 3}
	v := reflect.ValueOf(r).Elem()
	for i := 0; i < v.NumField(); i++ {
		f := v.Type().Field(i)
		p := unsafe.Pointer(uintptr(unsafe.Pointer(v.UnsafeAddr())) + f.Offset)
		fmt.Printf("%s %v %+v\n", f.Name, f.Type, reflect.NewAt(f.Type, p).Elem().Interface())
		fmt.Printf("%+v\n", reflect.NewAt(f.Type, unsafe.Pointer(v.Field(i).UnsafeAddr())).Elem().Interface())
	}
}
