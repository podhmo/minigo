package main

import (
	"fmt"
	"net/url"
	"reflect"
	"time"
	"unsafe"
)

func main() {
	v := reflect.NewAt(reflect.TypeOf(time.Time{}), nil)
	fmt.Println(v.IsNil(), v.Type(), v.Interface().(*time.Time) == nil)
	for _, t := range []reflect.Type{reflect.TypeOf(url.URL{}), reflect.TypeOf(time.Second), reflect.TypeOf(1), reflect.TypeOf(""), reflect.TypeOf([]int{}), reflect.TypeOf(map[string]int{}), reflect.TypeOf(&time.Time{}), reflect.TypeOf([]time.Time{}), reflect.TypeOf((*error)(nil)).Elem(), reflect.TypeOf(func() {})} {
		v := reflect.NewAt(t, nil)
		fmt.Println(v.IsNil(), v.Type(), v.Kind(), v.Interface() == nil, reflect.TypeOf(v.Interface()), v.Pointer())
	}
	var p unsafe.Pointer
	w := reflect.NewAt(reflect.TypeOf(url.URL{}), p)
	u := w.Interface().(*url.URL)
	fmt.Println(u == nil, w.Elem().IsValid())
}
