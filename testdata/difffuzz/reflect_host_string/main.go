package main

import (
	"fmt"
	"html/template"
	"reflect"
	"time"
)

func main() {
	h := template.HTML("xy")
	v := reflect.ValueOf(&h).Elem()
	for _, set := range []func(){
		func() {},
		func() { v.SetString("abc") },
		func() { v.Set(reflect.ValueOf(template.HTML("<b>"))) },
		func() { h = "plain" },
	} {
		set()
		fmt.Println(v.String(), v.Len(), v.Index(1).Uint(), v.Slice(0, 1), v.Slice(1, 2).Type(), v.IsZero(), v.Type(), v.Interface() == any(h), h)
		for i, r := range v.Seq2() {
			fmt.Print(i, r, " ")
		}
		fmt.Println(v.Convert(reflect.TypeFor[string]()).Interface())
	}
	v.SetString("")
	fmt.Println(v.IsZero(), v.Len(), h == "")
	a := []any{template.HTML("in"), time.Second, time.March}
	for _, x := range a {
		e := reflect.ValueOf(a).Index(0).Elem()
		fmt.Println(e.Len(), e.String(), reflect.TypeOf(x).PkgPath(), reflect.TypeOf(x).Name())
	}
	fmt.Println(reflect.ValueOf(a).Index(1).Elem().Type() == reflect.TypeOf(a[1]))
}
