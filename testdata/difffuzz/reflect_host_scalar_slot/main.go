package main

import (
	"fmt"
	"reflect"
	"time"
)

func try(n string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println(n, "PANIC", r)
		}
	}()
	fmt.Print(n, " ")
	f()
}

// A variable of a host scalar type holds the host value itself when it was
// set from a constant (time.Second) or arithmetic on one. reflect has to
// see its type and value through a pointer, an interface and reflect.New.
func main() {
	x := time.Second
	try("ptr", func() {
		v := reflect.ValueOf(&x)
		fmt.Println(v.Type(), v.Elem().Kind(), v.Elem().Type(), v.Elem().Int())
	})
	try("typed", func() {
		var y time.Duration = time.Second
		v := reflect.ValueOf(&y)
		fmt.Println(v.Type(), v.Elem().Int())
	})
	try("calc", func() { y := 2 * time.Second; v := reflect.ValueOf(&y); fmt.Println(v.Type(), v.Elem().Int()) })
	try("any", func() {
		a := []any{time.Second}
		v := reflect.ValueOf(a).Index(0)
		fmt.Println(v.Kind(), v.Elem().Type(), v.Elem().Int())
	})
	try("anynew", func() {
		a := []any{time.Second}
		e := reflect.ValueOf(a).Index(0).Elem()
		n := reflect.New(e.Type())
		n.Elem().Set(e)
		fmt.Println(n.Elem().Int(), n.Elem().Interface(), n.Type())
	})
	try("anymonth", func() {
		a := map[string]any{"a": time.March}
		e := reflect.ValueOf(a).MapIndex(reflect.ValueOf("a")).Elem()
		n := reflect.New(e.Type())
		n.Elem().Set(e)
		fmt.Println(n.Elem().Int(), n.Elem().Interface(), n.Type())
	})
	try("setint", func() { v := reflect.ValueOf(&x).Elem(); v.SetInt(5); fmt.Println(x) })
	try("set", func() { v := reflect.ValueOf(&x).Elem(); v.Set(reflect.ValueOf(time.Minute)); fmt.Println(x) })
	try("iface", func() {
		var a any = time.Second
		v := reflect.ValueOf(&a).Elem()
		fmt.Println(v.Kind(), v.Elem().Type(), v.Elem().Int())
	})
	try("newtypefor", func() {
		n := reflect.New(reflect.TypeFor[time.Duration]())
		n.Elem().Set(reflect.ValueOf(time.Second))
		_, ok := reflect.TypeAssert[time.Duration](n.Elem())
		fmt.Println(n.Elem().Int(), n.Elem().Interface(), n.Type(), ok)
	})
	try("typeptr", func() { fmt.Println(reflect.TypeOf(&x), reflect.TypeOf(&x).Elem()) })
	try("verbT", func() { fmt.Printf("%T %v\n", &x, *(&x)) })
}
