// IsZero of an interface looks at the interface, not at the value in it.
package main

import (
	"fmt"
	"reflect"
)

type In struct {
	A int
	B string
}
type C struct {
	P *bool
	I any
	S any
	L []any
}

func show(v reflect.Value) {
	fmt.Println(v.Kind(), v.IsValid() && v.IsZero())
	if v.Kind() == reflect.Interface && !v.IsNil() {
		e := v.Elem()
		fmt.Println(e.Kind(), e.IsZero())
		if e.Kind() == reflect.Struct {
			fmt.Println(e.NumField(), e.Field(0))
		}
	}
}
func main() {
	c := C{I: In{}, S: &In{1, "x"}, L: []any{In{2, "y"}, nil, map[string]int{}}}
	v := reflect.ValueOf(c)
	for i := range v.NumField() {
		show(v.Field(i))
	}
	for i := range v.Field(3).Len() {
		show(v.Field(3).Index(i))
	}
	pv := reflect.ValueOf(&c).Elem()
	for i := range pv.NumField() {
		show(pv.Field(i))
	}
}
