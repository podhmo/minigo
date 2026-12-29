package main

import (
	"errors"
	"fmt"
	"reflect"
	"time"
)

var errT = reflect.TypeOf((*error)(nil)).Elem()

type T struct{ F int }

func mk(typ reflect.Type, err error) any {
	return reflect.MakeFunc(typ, func(args []reflect.Value) []reflect.Value {
		res := make([]reflect.Value, typ.NumOut())
		res[len(res)-1] = reflect.ValueOf(err).Convert(errT)
		for i, v := range res {
			if !v.IsValid() {
				res[i] = reflect.Zero(typ.Out(i))
			}
		}
		return res
	}).Interface()
}

func main() {
	e := errors.New("test")
	var f1 func(a int64) error
	reflect.ValueOf(&f1).Elem().Set(reflect.ValueOf(mk(reflect.TypeOf(f1), e)))
	fmt.Println(f1(1) == e, f1(1))
	var f2 func(string) (T, error)
	reflect.ValueOf(&f2).Elem().Set(reflect.ValueOf(mk(reflect.TypeOf(f2), e)))
	t, err := f2("x")
	fmt.Println(t, err)

	now := time.Unix(0, 0).UTC()
	for _, x := range []any{&now, now} {
		v := reflect.ValueOf(x)
		w := reflect.New(v.Type()).Elem()
		w.Set(v)
		fmt.Println(w.Type(), w.Interface())
		pt := reflect.PointerTo(v.Type())
		fmt.Println(pt, pt.NumMethod() > 0, w.Addr().NumMethod() == pt.NumMethod())
		var pv reflect.Value = w
		if w.Kind() == reflect.Pointer {
			pv = w.Elem()
		}
		at := pv.Addr()
		mt := reflect.PointerTo(pv.Type())
		fmt.Println(at.NumMethod() == mt.NumMethod())
		m, _ := mt.MethodByName("Year")
		fmt.Println(m.Index < at.NumMethod(), at.Method(m.Index).Call(nil)[0].Interface())
	}
}
