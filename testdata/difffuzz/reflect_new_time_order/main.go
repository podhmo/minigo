// The same with reflect.TypeOf(time.Time{}) evaluated first.
package main

import (
	"fmt"
	"reflect"
	"time"
)

type R struct{ P *time.Time }

var tt = reflect.TypeOf(time.Time{})

func fill(r any) {
	v := reflect.ValueOf(r).Elem().Field(0)
	v.Set(reflect.New(v.Type().Elem()))
	fmt.Println(v.Elem().Addr().Interface().(interface{ UnmarshalText([]byte) error }).UnmarshalText([]byte("2016-12-06T19:09:05Z")))
}
func main() {
	w := time.Date(2016, 12, 6, 19, 9, 5, 0, time.UTC)
	_ = tt.Kind()
	var r R
	fill(&r)
	var x, y any = w, *r.P
	fmt.Println(x == y, reflect.DeepEqual(x, y), w == *r.P)
}
