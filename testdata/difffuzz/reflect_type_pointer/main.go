package main

import (
	"fmt"
	"reflect"
	"time"
)

type S struct{ A int }

func id(t reflect.Type) uintptr { return reflect.ValueOf(t).Pointer() }
func main() {
	a, b, c := id(reflect.TypeOf(S{})), id(reflect.TypeOf(time.Time{})), id(reflect.TypeOf(1))
	fmt.Println(a == b, a == c, b == c, a != 0, b != 0, c != 0, a == id(reflect.TypeOf(S{})), b == id(reflect.TypeOf(time.Now())), reflect.TypeOf(a))
}
