package main

import (
	"fmt"
	"reflect"
	"sync/atomic"
)

type T struct{ n int }
type S struct {
	p atomic.Pointer[T]
	i atomic.Int64
	b atomic.Bool
	v atomic.Value
}

func main() {
	var s S
	s.p.Store(&T{3})
	s.i.Store(4)
	v := reflect.ValueOf(&s).Elem()
	for i := range v.NumField() {
		f := v.Field(i)
		fmt.Println(f.Type(), f.NumField(), f.IsZero())
		for j := range f.NumField() {
			tf := f.Type().Field(j)
			if i == 0 && j == 0 {
				continue // its type names T
			}
			fmt.Println(" ", tf.Name, tf.Type, tf.Offset, f.Field(j).Kind(), f.Field(j).IsZero(), f.Field(j).CanInterface())
		}
	}
	fmt.Println(v.Field(0).Field(2).UnsafePointer() == nil, v.Field(1).Field(2).Int())
	var q atomic.Pointer[int]
	fmt.Println(reflect.ValueOf(&q).Elem().IsZero())
	_, ok := reflect.TypeOf(q).FieldByName("v")
	fmt.Println(ok)
}
