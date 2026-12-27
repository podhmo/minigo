// Unexported fields of an unnamed struct have a package path.
package main

import (
	"fmt"
	"reflect"
)

type Z interface{ IsZero() bool }

func om(v reflect.Value) bool {
	if z, ok := v.Interface().(Z); ok {
		return z.IsZero()
	}
	if v.Kind() == reflect.Struct {
		t := v.Type()
		fmt.Println("n", v.NumField())
		for i := v.NumField() - 1; i >= 0; i-- {
			fmt.Println(t.Field(i).Name, t.Field(i).PkgPath)
			if t.Field(i).PkgPath != "" {
				continue
			}
			if !om(v.Field(i)) {
				return false
			}
		}
		return true
	}
	return v.IsZero()
}

type P struct{}

func main() {
	a := struct {
		A struct{ X, y int } `yaml:"a,omitempty"`
	}{struct{ X, y int }{1, 2}}
	rv := reflect.ValueOf(a)
	fmt.Println(om(rv.Field(0)))
	b := struct {
		A struct{ X, y int } `yaml:"a,omitempty"`
	}{struct{ X, y int }{0, 2}}
	fmt.Println(om(reflect.ValueOf(&b).Elem().Field(0)))
	c := struct {
		A struct{} `yaml:"a,omitempty"`
	}{}
	fmt.Println(om(reflect.ValueOf(c).Field(0)), reflect.TypeOf(c).Field(0).Type.NumField())
	d := struct {
		A P
		B *P
		T struct{ A int }
	}{}
	fmt.Println(om(reflect.ValueOf(&d).Elem().Field(0)), om(reflect.ValueOf(d)))
}
