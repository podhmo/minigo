package main

import (
	"encoding/json"
	"fmt"
	"reflect"
	"time"
)

func try(t reflect.Type) {
	defer func() { fmt.Println(recover()) }()
	dst := reflect.New(t).Elem()
	fmt.Println(dst.IsNil())
	typ := dst.Type()
	dst.Set(reflect.New(typ.Elem()))
	fmt.Println(dst.Interface())
}

func main() {
	d := time.Unix(0, 0).UTC()
	v := reflect.ValueOf(d)
	fmt.Println(reflect.PointerTo(v.Type()).NumMethod())
	w := reflect.New(v.Type()).Elem()
	w.Set(v)
	_ = w.Addr().Interface().(json.Marshaler)
	fmt.Println(w.Addr().Type(), v.Type() == reflect.TypeOf(time.Time{}))
	try(reflect.TypeOf(func(*time.Time) {}).In(0))
	try(reflect.TypeOf((*time.Time)(nil)))
	try(reflect.PointerTo(v.Type()))
	try(w.Addr().Type())
}

func init() {
	d := time.Unix(0, 0).UTC()
	w := reflect.New(reflect.TypeOf(d)).Elem()
	w.Set(reflect.ValueOf(d))
	dst := reflect.New(w.Addr().Type()).Elem()
	p := new(time.Time)
	dst.Set(reflect.ValueOf(p))
	*p = time.Unix(5, 0).UTC()
	fmt.Println(dst.Interface(), dst.Interface() == any(p))
	dst.Elem().Set(reflect.ValueOf(time.Unix(9, 0).UTC()))
	fmt.Println(*p)
}
