// A value that contains itself has a type like any other.
package main

import (
	"fmt"
	"reflect"
)

type node struct{ next any }

func main() {
	var a any
	a = &a
	v := reflect.ValueOf(a)
	fmt.Println(v.Type(), v.Elem().Kind(), v.Elem().Elem().Type())
	fmt.Println(reflect.ValueOf(&a).UnsafePointer() == v.UnsafePointer())
	n := &node{}
	n.next = n
	w := reflect.ValueOf(n)
	fmt.Println(w.Type(), w.Elem().Field(0).Elem().Type())
	m := map[string]any{}
	m["m"] = m
	x := reflect.ValueOf(m)
	fmt.Println(x.Type(), x.MapIndex(reflect.ValueOf("m")).Elem().UnsafePointer() == x.UnsafePointer())
	s := []any{nil}
	s[0] = s
	y := reflect.ValueOf(s)
	fmt.Println(y.Type(), y.Index(0).Elem().UnsafePointer() == y.UnsafePointer())
	var p any
	q := &p
	p = &q
	fmt.Println(reflect.TypeOf(p), reflect.ValueOf(&p).Elem().Elem().Elem().Elem().Kind())
}
