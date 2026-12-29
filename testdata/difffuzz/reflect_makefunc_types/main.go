package main

import (
	"fmt"
	"io"
	"reflect"
	"strings"
)

type F func(int) string
type T struct{ A int }
type E struct {
	*strings.Builder
	io.Reader
	*T2
}
type T2 struct{}

func (T2) Foo(a int) string { return "" }

func mk(t reflect.Type) any {
	return reflect.MakeFunc(t, func(a []reflect.Value) []reflect.Value {
		var out []reflect.Value
		for i := range t.NumOut() {
			out = append(out, reflect.Zero(t.Out(i)))
		}
		return out
	}).Interface()
}

func main() {
	type L struct{ B string }
	for _, x := range []any{F(nil), func(int) {}, func(T, ...string) (int, error) { return 0, nil }, func(L) *L { return nil }, func(io.Reader) {}, func(reflect.Value) reflect.Type { return nil }, func(map[string]T) []L { return nil }} {
		t := reflect.TypeOf(x)
		f := mk(t)
		ft := reflect.TypeOf(f)
		fmt.Printf("%T %v %v %v", f, ft, ft == t, ft.Kind())
		for i := range ft.NumIn() {
			fmt.Print(" ", ft.In(i))
		}
		_, a := f.(F)
		_, b := f.(func(int) string)
		_, c := f.(func(int))
		_, d := f.(func(T, ...string) (int, error))
		_, e := f.(func(L) *L)
		_, g := f.(func(io.Reader))
		_, h := f.(func(reflect.Value) reflect.Type)
		_, k := f.(func(map[string]T) []L)
		fmt.Println(a, b, c, d, e, g, h, k)
	}
	i := reflect.TypeOf(0)
	s := reflect.TypeOf("")
	lt := reflect.TypeOf(L{})
	for _, t := range []reflect.Type{
		reflect.FuncOf([]reflect.Type{i}, []reflect.Type{s}, false),
		reflect.FuncOf([]reflect.Type{lt}, []reflect.Type{reflect.PointerTo(lt)}, false),
		reflect.FuncOf([]reflect.Type{reflect.TypeOf(T{}), reflect.SliceOf(s)}, []reflect.Type{i, reflect.TypeFor[error]()}, true),
	} {
		f := mk(t)
		_, b := f.(func(int) string)
		_, d := f.(func(T, ...string) (int, error))
		_, e := f.(func(L) *L)
		fmt.Printf("%T %v %v\n", f, reflect.TypeOf(f), reflect.TypeOf(f) == t)
		fmt.Println(b, d, e)
	}
	ev := reflect.ValueOf(E{})
	for _, n := range []string{"Foo", "Read", "String", "None"} {
		m := ev.MethodByName(n)
		fmt.Println(n, m.IsValid())
		if m.IsValid() {
			fmt.Println(m.Type())
			func() {
				defer func() { fmt.Println(recover()) }()
				var in []reflect.Value
				for i := range m.Type().NumIn() {
					in = append(in, reflect.Zero(m.Type().In(i)))
				}
				m.Call(in)
			}()
		}
	}
}
