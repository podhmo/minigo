package main

import (
	"fmt"
	"reflect"
)

func main() {
	type Foo struct{ A int }
	e := reflect.TypeOf(struct{}{})
	x := reflect.MakeMap(reflect.MapOf(reflect.TypeOf([2]Foo{}).Elem(), e)).Interface()
	_, ok := x.(map[Foo]struct{})
	fmt.Printf("%T %v\n", x, ok)
	x = reflect.MakeMap(reflect.MapOf(reflect.TypeOf([]*Foo{}).Elem(), e)).Interface()
	_, ok = x.(map[*Foo]struct{})
	fmt.Printf("%T %v\n", x, ok)
	x = reflect.MakeMap(reflect.MapOf(e, reflect.TypeOf(Foo{}))).Interface()
	_, ok = x.(map[struct{}]Foo)
	fmt.Printf("%T %v\n", x, ok)
	x = reflect.MakeSlice(reflect.SliceOf(reflect.TypeOf(&Foo{})), 0, 0).Interface()
	_, ok = x.([]*Foo)
	fmt.Printf("%T %v\n", x, ok)
	x = reflect.New(reflect.TypeOf(Foo{})).Interface()
	_, ok = x.(*Foo)
	fmt.Printf("%T %v\n", x, ok)
	x = reflect.MakeMap(reflect.MapOf(reflect.TypeOf(0), reflect.TypeOf(Foo{}))).Interface()
	_, ok = x.(map[int]Foo)
	fmt.Printf("%T %v\n", x, ok)
}
