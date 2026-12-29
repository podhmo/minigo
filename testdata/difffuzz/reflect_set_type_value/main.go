package main

import (
	"fmt"
	"reflect"
)

func main() {
	s := make([]reflect.Type, 1)
	reflect.ValueOf(s).Index(0).Set(reflect.ValueOf(reflect.TypeOf(0)))
	fmt.Println(s[0], s[0].Kind())
	m := map[string]reflect.Type{}
	reflect.ValueOf(m).SetMapIndex(reflect.ValueOf("a"), reflect.ValueOf(reflect.TypeOf(0)))
	fmt.Println(m["a"], m["a"].Kind())
	v := []reflect.Value{{}}
	reflect.ValueOf(v).Index(0).Set(reflect.ValueOf(reflect.ValueOf(3)))
	fmt.Println(v[0], v[0].Kind())
}
