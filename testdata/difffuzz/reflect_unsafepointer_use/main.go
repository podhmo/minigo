// The result of reflect.Value.UnsafePointer is an unsafe.Pointer: it prints, converts and keys a map as one.
package main

import (
	"fmt"
	"reflect"
	"unsafe"
)

type S struct{ A, B int }

func main() {
	m := map[string]int{"a": 1}
	p := reflect.ValueOf(m).UnsafePointer()
	fmt.Println(p == reflect.ValueOf(&m).Elem().UnsafePointer())
	fmt.Println(uintptr(p) == uintptr(reflect.ValueOf(m).UnsafePointer()))
	fmt.Println(fmt.Sprintf("%p", p) == fmt.Sprintf("%p", m), fmt.Sprint(p) == fmt.Sprintf("%p", m))
	s := []S{{1, 2}, {3, 4}}
	q := (*S)(unsafe.Add(reflect.ValueOf(s).UnsafePointer(), unsafe.Sizeof(s[0])))
	q.B = 9
	fmt.Println(s, unsafe.Slice((*S)(reflect.ValueOf(s).UnsafePointer()), 2))
	fmt.Println(*(*S)(reflect.ValueOf(&s[1]).UnsafePointer()))
	e := []int{}
	fmt.Println(reflect.ValueOf(e).UnsafePointer() != nil, reflect.ValueOf([]int(nil)).UnsafePointer() == nil)
	seen := map[unsafe.Pointer]int{}
	seen[p]++
	seen[reflect.ValueOf(m).UnsafePointer()]++
	fmt.Println(len(seen), seen[p])
	fmt.Println(reflect.TypeOf(p), reflect.ValueOf(p).Kind(), reflect.ValueOf(p).Pointer() == reflect.ValueOf(m).Pointer(), reflect.ValueOf(p).UnsafePointer() == p)
	var np *int
	var a any = reflect.ValueOf(np).UnsafePointer()
	fmt.Printf("%T %v\n", a, a == unsafe.Pointer(nil))
}
