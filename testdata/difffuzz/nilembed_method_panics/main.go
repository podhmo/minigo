package main

import (
	"encoding"
	"encoding/json"
	"fmt"
	"reflect"
	"time"
)

func try(n string, f func() any) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println(n, "panic", r)
		}
	}()
	fmt.Println(n, f())
}

func main() {
	type ep struct{ *time.Time }
	type ej struct{ json.Marshaler }
	type et struct{ encoding.TextMarshaler }
	type os struct{ fmt.Stringer }
	for i, v := range []any{ep{}, &ep{}, ej{}, &ej{}, et{}, map[string]any{"i": ep{}}} {
		try(fmt.Sprint("json", i), func() any { b, err := json.Marshal(v); return fmt.Sprint(string(b), err) })
	}
	for i, v := range []any{ep{}, &ep{}, os{}, &os{}, os{(*time.Time)(nil)}, &os{(*time.Time)(nil)}, os{&ep{}}, os{&os{(*time.Time)(nil)}}} {
		s, ok := v.(fmt.Stringer)
		fmt.Println(i, ok)
		try(fmt.Sprint("str", i), func() any { return s.String() })
		try(fmt.Sprint("spr", i), func() any { return fmt.Sprintf("%v", v) })
		try(fmt.Sprint("sps", i), func() any { return fmt.Sprintf("%s", v) })
	}
	type box struct{ V any }
	for i, v := range []any{box{[]int{1}}, box{1}, [1]any{[]int{1}}, [1]any{2}, [2]box{{1}, {map[int]int{}}}, &box{[]int{1}}, box{box{func() {}}}, struct{ a any }{[]int{}}} {
		try(fmt.Sprint("cmp", i), func() any { return reflect.ValueOf(v).Comparable() })
	}
	var a any = []int{1}
	try("iface", func() any { return reflect.ValueOf(&a).Elem().Comparable() })
}
