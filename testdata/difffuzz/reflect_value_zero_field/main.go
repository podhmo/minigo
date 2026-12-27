// reflect.Zero of reflect.Value, and time.Time fields read through reflect.
package main

import (
	"fmt"
	"reflect"
	"time"
)

type T struct{ A int }

func main() {
	z := reflect.Zero(reflect.TypeOf(reflect.Value{})).Interface()
	v := reflect.ValueOf(nil)
	fmt.Println(v == z, reflect.ValueOf(1) == z, z == v, v == reflect.Value{})
	x := 1
	a, b := reflect.ValueOf(&x), reflect.ValueOf(&x)
	fmt.Println(a == b, a == reflect.ValueOf(new(int)))
	m := map[any]int{v: 1}
	fmt.Println(m[z])
	type S struct{ Start, End time.Time }
	s := S{time.Now(), time.Now()}
	f := reflect.ValueOf(s).Field(0)
	fmt.Println(f.Kind(), f.NumField(), f.Type())
	g := reflect.ValueOf(&s).Elem().Field(0)
	fmt.Println(g.NumField(), g.Type().NumField())
}
