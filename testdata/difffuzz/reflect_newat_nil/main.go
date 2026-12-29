package main

import (
	"fmt"
	"reflect"
	"unsafe"
)

type T struct{ A int }

func (t *T) M() string { return fmt.Sprint(t == nil) }

func main() {
	v := reflect.NewAt(reflect.TypeOf(T{}), nil)
	fmt.Println(v.IsNil(), v.Type(), v.Kind(), v.IsZero())
	x := v.Interface()
	fmt.Println(x == nil, x.(*T) == nil, x.(interface{ M() string }).M())
	fmt.Printf("%v %T\n", x, x)
	var p *int
	w := reflect.NewAt(reflect.TypeOf(0), unsafe.Pointer(p))
	fmt.Println(w.IsNil(), w.Interface().(*int) == p)
}
