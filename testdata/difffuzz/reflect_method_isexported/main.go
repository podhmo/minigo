// Method.IsExported and Method types.
package main

import (
	"fmt"
	"reflect"
)

type S struct{}

func (S) Hello(n int) string { return fmt.Sprint(n) }

func main() {
	t := reflect.TypeOf(S{})
	for i := 0; i < t.NumMethod(); i++ {
		m := t.Method(i)
		fmt.Println(m.Name, m.IsExported(), m.Type)
	}
	m, ok := t.MethodByName("Hello")
	fmt.Println(m.IsExported(), ok)
	it := reflect.TypeOf((*fmt.Stringer)(nil)).Elem()
	fmt.Println(it.Method(0).IsExported())
	ft := reflect.FuncOf([]reflect.Type{reflect.TypeOf(0), reflect.TypeOf([]string{})}, []reflect.Type{reflect.TypeOf("")}, true)
	fmt.Println(ft, ft == reflect.TypeOf(func(int, ...string) string { return "" }), ft.IsVariadic(), ft.NumIn())
	fn := reflect.MakeFunc(ft, func(a []reflect.Value) []reflect.Value {
		return []reflect.Value{reflect.ValueOf(fmt.Sprint(a[0].Int(), a[1].Len()))}
	})
	fmt.Println(fn.Call([]reflect.Value{reflect.ValueOf(1), reflect.ValueOf("a"), reflect.ValueOf("b")})[0])
}
