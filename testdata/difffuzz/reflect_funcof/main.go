// reflect.FuncOf.
package main

import (
	"bytes"
	"fmt"
	"reflect"
)

type S struct{ N int }

func main() {
	anyT := reflect.TypeOf((*any)(nil)).Elem()
	errT := reflect.TypeOf((*error)(nil)).Elem()
	sT := reflect.TypeOf(S{})
	ft := reflect.FuncOf([]reflect.Type{anyT}, []reflect.Type{anyT}, false)
	fmt.Println(ft, ft == reflect.TypeOf(func(any) any { return nil }), ft.In(0) == anyT, ft.Out(0) == anyT)
	ft = reflect.FuncOf([]reflect.Type{sT, reflect.PointerTo(sT), reflect.TypeOf(&bytes.Buffer{}), reflect.SliceOf(sT)}, []reflect.Type{sT, errT}, true)
	fmt.Println(ft, ft.NumIn(), ft.In(1), ft.In(2), ft.In(3), ft.Out(0) == sT, ft.Out(1), ft.IsVariadic(), ft.Kind(), ft.Name() == "")
	fmt.Println(ft == reflect.TypeOf(func(S, *S, *bytes.Buffer, ...S) (s S, err error) { return }))
	fmt.Println(reflect.TypeOf(func(S, *S, *bytes.Buffer, ...S) (s S, err error) { return }).AssignableTo(ft))
	fmt.Println(reflect.FuncOf(nil, nil, false))
	g := reflect.FuncOf([]reflect.Type{sT}, []reflect.Type{sT}, false)
	f := reflect.MakeFunc(g, func(a []reflect.Value) []reflect.Value {
		return []reflect.Value{reflect.ValueOf(S{a[0].Interface().(S).N * 2})}
	}).Interface().(func(S) S)
	fmt.Println(f(S{4}))
	defer func() { fmt.Println(recover()) }()
	reflect.FuncOf([]reflect.Type{sT}, nil, true)
}
