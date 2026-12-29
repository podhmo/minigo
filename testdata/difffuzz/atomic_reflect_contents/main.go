package main

import (
	"fmt"
	"reflect"
	"sync/atomic"
)

type T struct{ n int }

func main() {
	var v atomic.Value
	f := reflect.ValueOf(&v).Elem().Field(0)
	fmt.Println(f.Kind(), f.IsNil(), f.Elem().IsValid(), f.Type())
	v.Store(T{7})
	rv := reflect.ValueOf(&v).Elem()
	f = rv.Field(0)
	fmt.Println(rv.IsZero(), f.Kind(), f.IsNil(), f.Elem().Type(), f.Elem().Field(0).Int())
	fmt.Println(rv.FieldByName("v").Elem().Type())
	var a, b atomic.Pointer[T]
	x := &T{1}
	a.Store(x)
	b.Store(x)
	pa, pb := reflect.ValueOf(&a).Elem().FieldByName("v"), reflect.ValueOf(&b).Elem().FieldByName("v")
	fmt.Println(pa.UnsafePointer() == pb.UnsafePointer(), pa.IsNil())
	b.Store(&T{1})
	pb = reflect.ValueOf(&b).Elem().FieldByName("v")
	fmt.Println(pa.UnsafePointer() == pb.UnsafePointer())
	fmt.Println(reflect.DeepEqual(&a, &a), a.Load().n)
}
