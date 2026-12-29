package main

import (
	"bytes"
	"fmt"
	"reflect"
	"time"
)

func main() {
	typ := reflect.TypeOf(func(*time.Time) {}).In(0)
	dst := reflect.New(typ).Elem()
	fmt.Println(dst.IsNil())
	dst.Set(reflect.New(typ.Elem()))
	fmt.Println(dst.IsNil(), dst.Interface().(*time.Time).IsZero())
	p := new(time.Time)
	dst.Set(reflect.ValueOf(p))
	*p = time.Unix(5, 0).UTC()
	fmt.Println(dst.Interface(), dst.Interface() == any(p))
	dst.Elem().Set(reflect.ValueOf(time.Unix(9, 0).UTC()))
	fmt.Println(*p)
	b := reflect.New(reflect.TypeOf((*bytes.Buffer)(nil))).Elem()
	b.Set(reflect.New(b.Type().Elem()))
	b.Interface().(*bytes.Buffer).WriteString("x")
	fmt.Println(b.Interface())
}
