// type T time.Time has the fields of time.Time under its own name.
package main

import (
	"bytes"
	"fmt"
	"reflect"
	"time"
)

type MyT time.Time
type MB bytes.Buffer
type H struct {
	T MyT
	P *MyT
}

func main() {
	x := MyT(time.Unix(5, 0).UTC())
	v := reflect.ValueOf(x)
	fmt.Println(v.Type(), v.NumField(), v.Field(1).Kind(), v.Field(0).CanInterface(), v.CanAddr(), v.Interface() == any(x), v.Type() == reflect.TypeFor[MyT](), v.Type().ConvertibleTo(reflect.TypeFor[time.Time]()))
	fmt.Println(v.Convert(reflect.TypeFor[time.Time]()).Interface().(time.Time).Unix())
	fmt.Println(reflect.ValueOf(time.Unix(7, 0).UTC()).Convert(v.Type()).Interface().(MyT) == MyT(time.Unix(7, 0).UTC()))
	h := H{T: x, P: &x}
	w := reflect.ValueOf(&h).Elem()
	fmt.Println(w.Field(0).Type(), w.Field(1).Type(), w.Field(1).Elem().Type(), w.Field(0).NumField())
	w.Field(0).Set(reflect.Zero(v.Type()))
	fmt.Println(h.T == MyT{}, v.IsZero(), reflect.ValueOf(h.T).IsZero())
	fmt.Println(reflect.DeepEqual(h.T, MyT{}), reflect.DeepEqual(x, x))
	n := reflect.New(v.Type())
	n.Elem().Set(v)
	fmt.Println(*(n.Interface().(*MyT)) == x, n.Type())
	fmt.Println(reflect.TypeOf(MB{}).NumField(), reflect.TypeOf(MB{}).Field(0).Name)
}
