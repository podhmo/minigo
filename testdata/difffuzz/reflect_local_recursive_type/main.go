package main

import (
	"fmt"
	"reflect"
)

func main() {
	type (
		P *P
		S []S
		M map[int]M
		N struct{ n *N }
	)
	var p P
	p = &p
	s := S{nil}
	s[0] = s
	m := M{}
	m[0] = m
	for _, x := range []any{p, s, m, new(P), N{}} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					fmt.Println("PANIC", r)
				}
			}()
			v := reflect.ValueOf(x)
			fmt.Println(v.Type(), v.Kind())
			if v.Kind() == reflect.Struct {
				fmt.Println(v.Field(0).Type(), v.Field(0).Kind())
				return
			}
			fmt.Println(v.Type(), v.Kind(), v.Type().Elem(), v.Type().Elem().Kind(), v.Type().Elem() == v.Type())
			if v.Kind() == reflect.Pointer {
				v = v.Elem()
			} else if v.Kind() == reflect.Slice {
				v = v.Index(0)
			} else {
				v = v.MapIndex(v.MapKeys()[0])
			}
			fmt.Println(v.Type(), v.Kind(), v.IsNil())
		}()
	}
}
