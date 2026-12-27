package main

import (
	"bytes"
	"fmt"
	"reflect"
	"regexp"
	"time"
	"unsafe"
)

type T struct {
	n int
	t time.Time
	b bytes.Buffer
}

func main() {
	v := reflect.ValueOf(&T{}).Elem()
	fmt.Println(v.Field(1).IsZero(), v.Field(2).IsZero(), v.IsZero())
	w := reflect.NewAt(v.Field(1).Type(), unsafe.Pointer(v.Field(1).UnsafeAddr())).Elem()
	fmt.Println(w.IsZero())
	fmt.Println(reflect.ValueOf(w.Interface()).Convert(w.Type()).IsZero())
	x := reflect.New(v.Type()).Elem()
	x.Set(reflect.ValueOf(T{}))
	fmt.Println(x.Field(1).IsZero(), x.Field(2).IsZero(), x.IsZero())
	a := []*regexp.Regexp{nil, regexp.MustCompile("a*b")}
	b := []*regexp.Regexp{nil, regexp.MustCompile("a*b")}
	fmt.Println(a[1] == b[1])
	av := reflect.ValueOf(a).Index(1)
	fmt.Println(av.Kind(), av.IsNil(), av.Elem().Kind(), av.Elem().Field(0).CanInterface(), av.Type().Elem().Field(0).PkgPath, av.Elem().NumField(), av.Elem().CanAddr(), av.Elem().Field(0).CanAddr())
	type U struct{ F any }
	av = reflect.ValueOf(U{a[1]}).Field(0).Elem()
	fmt.Println(av.Kind(), av.Type(), av.Elem().Type(), av.CanInterface())
}
