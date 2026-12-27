package main

import (
	"fmt"
	"reflect"
	"time"
	"unsafe"
)

type S struct{ a, b int }
type N struct {
	m  map[string]int
	p  *S
	s  S
	ss []S
	sp []*S
	e  error
	i  any
	f  func()
	t  time.Time
	d  time.Duration
	tp *time.Time
	nm map[string]int
}

func walk(v reflect.Value, d int) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			fmt.Println(d, "nil", v.Type())
			return
		}
	}
	if !v.CanInterface() && v.CanAddr() {
		v = reflect.NewAt(v.Type(), unsafe.Pointer(v.UnsafeAddr())).Elem()
	}
	fmt.Println(d, v.Kind(), v.Type(), v.CanInterface())
	switch v.Kind() {
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[time.Time]() {
			fmt.Println(v.Interface().(time.Time).IsZero())
			return
		}
		for i := range v.NumField() {
			fmt.Println(v.Type().Field(i).Name)
			walk(v.Field(i), d+1)
		}
	case reflect.Pointer, reflect.Interface:
		walk(v.Elem(), d+1)
	case reflect.Map:
		fmt.Println(len(v.MapKeys()), v.Len())
	case reflect.Slice:
		for i := range v.Len() {
			walk(v.Index(i), d+1)
		}
	}
}
func main() {
	tt := time.Unix(1, 0)
	n := &N{map[string]int{"a": 1}, &S{1, 2}, S{3, 4}, []S{{5, 6}}, []*S{{7, 8}, nil}, fmt.Errorf("x"), S{9, 1}, nil, tt, 3, &tt, nil}
	n.e = nil
	walk(reflect.ValueOf(n), 0)
}
