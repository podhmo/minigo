package main

import (
	"fmt"
	"reflect"
	"time"
)

type O struct{ S fmt.Stringer }

func main() {
	st := reflect.TypeFor[fmt.Stringer]()
	now := time.Date(2025, 3, 4, 5, 6, 7, 0, time.UTC)
	t1 := reflect.ValueOf(&now).Type()
	v := reflect.ValueOf(&now).Elem()
	fmt.Println(v.Interface() == any(now), v.Type())
	t := reflect.ValueOf(O{(*time.Time)(nil)}).Field(0).Elem().Type()
	fmt.Println(t, t.Implements(st), t.NumMethod(), t == t1)
	func() {
		defer func() { fmt.Println(recover()) }()
		O{(*time.Time)(nil)}.S.String()
	}()
	type P struct{ fmt.Stringer }
	var x any = P{(*time.Time)(nil)}
	func() {
		defer func() { fmt.Println(recover()) }()
		reflect.ValueOf(x).Interface().(fmt.Stringer).String()
	}()
}
