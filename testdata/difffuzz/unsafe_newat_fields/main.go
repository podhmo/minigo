package main

import (
	"fmt"
	"reflect"
	"unsafe"
)

type In struct {
	a int8
	b string
}
type T struct {
	x    bool
	y    int64
	in   In
	arr  [3]int32
	any  any
	ptr  *int
	name string
}

func at(v reflect.Value, i int) reflect.Value {
	f := v.Type().Field(i)
	return reflect.NewAt(f.Type, unsafe.Pointer(uintptr(unsafe.Pointer(v.UnsafeAddr()))+f.Offset)).Elem()
}

func main() {
	n := 5
	t := T{true, 7, In{1, "in"}, [3]int32{1, 2, 3}, "dyn", &n, "nm"}
	v := reflect.ValueOf(&t).Elem()
	for i := range v.NumField() {
		f := at(v, i)
		fmt.Println(v.Type().Field(i).Name, f.Type(), f.CanSet(), f.CanInterface())
		if f.Kind() != reflect.Ptr {
			fmt.Printf("%+v\n", f.Interface())
		}
	}
	at(v, 1).SetInt(99)
	at(v, 4).Set(reflect.ValueOf(3.5))
	at(at(v, 2), 1).SetString("deep")
	fmt.Println(t.y, t.any, t.in)
	g := v.Field(6)
	reflect.NewAt(g.Type(), unsafe.Pointer(g.UnsafeAddr())).Elem().SetString("set")
	fmt.Println(t.name)

	p := unsafe.Pointer(&t)
	*(*int64)(unsafe.Pointer(uintptr(p) + unsafe.Offsetof(t.y))) = 5
	*(*string)(unsafe.Add(p, unsafe.Offsetof(t.name))) = "viaadd"
	*(*int32)(unsafe.Pointer(uintptr(p) + unsafe.Offsetof(t.arr) + 4)) = 42
	fmt.Println(t.y, t.name, t.arr)
	s := []int32{10, 20, 30, 40}
	q := unsafe.Pointer(&s[1])
	fmt.Println(*(*int32)(unsafe.Pointer(uintptr(q) + 2*unsafe.Sizeof(s[0]))), *(*int32)(unsafe.Pointer(uintptr(q) - 4)))
	fmt.Println(*(*bool)(p))
	t.x = false
	fmt.Println(t.x)
}
