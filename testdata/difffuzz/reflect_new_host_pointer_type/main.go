package main

import (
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
	dst.Elem().Set(reflect.New(typ.Elem()).Elem())
	fmt.Println(dst.Interface())
}

func main() {
	try(reflect.TypeOf(func(*time.Time) {}).In(0))
	try(reflect.TypeOf((*time.Time)(nil)))
	try(reflect.ValueOf(func(*time.Time) {}).Type().In(0))
	var f any = func(*time.Time) {}
	try(reflect.ValueOf(f).Type().In(0))
	try(reflect.TypeOf(struct{ p *time.Time }{}).Field(0).Type)
}
