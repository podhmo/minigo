package main

import (
	"errors"
	"fmt"
	"reflect"
	"time"
)

var errT = reflect.TypeOf((*error)(nil)).Elem()

func main() {
	e := errors.New("test")
	c := reflect.ValueOf(e).Convert(errT)
	fmt.Println(c.Type(), c.IsNil(), c.Interface())
	typ := reflect.TypeOf((func(int) error)(nil))
	f := reflect.MakeFunc(typ, func(args []reflect.Value) []reflect.Value {
		return []reflect.Value{c}
	})
	fmt.Println(f.Call([]reflect.Value{reflect.ValueOf(1)})[0].Interface())
	g := f.Interface().(func(int) error)
	fmt.Println(g(1))
	h := reflect.MakeFunc(typ, func(args []reflect.Value) []reflect.Value {
		res := make([]reflect.Value, 1)
		res[0] = reflect.ValueOf(e).Convert(errT)
		for i, v := range res {
			if !v.IsValid() {
				res[i] = reflect.Zero(typ.Out(i))
			}
		}
		return res
	}).Interface().(func(int) error)
	fmt.Println(h(1))

	now := time.Unix(0, 0).UTC()
	v := reflect.ValueOf(&now)
	fmt.Println(v.NumMethod(), v.Elem().Addr().NumMethod(), v.Elem().NumMethod(), reflect.PointerTo(v.Elem().Type()).NumMethod(), v.Type().NumMethod())
	w := reflect.New(v.Type()).Elem()
	w.Set(v)
	fmt.Println(w.NumMethod(), w.Elem().Addr().NumMethod(), w.Elem().Addr().Type())
}
