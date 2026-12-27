// The same through reflect.DeepEqual and generics.
package main

import (
	"fmt"
	"reflect"
	"time"
)

type TS time.Time
type H struct{ T TS }

func p[T any](x T) (T, error) { var z T; return z, nil }
func main() {
	var z TS
	fmt.Println(reflect.DeepEqual(TS(time.Time{}), z), reflect.DeepEqual(TS(time.Time{}), TS{}))
	var a, b any = TS(time.Time{}), z
	fmt.Println(a == b, z == TS{}, TS(time.Time{}) == TS{})
	fmt.Printf("%T %T %v %v\n", a, b, a, b)
	fmt.Printf("%#v %#v\n", a, b)
	q, _ := p(TS(time.Now()))
	fmt.Println(reflect.DeepEqual(q, TS{}), reflect.DeepEqual(any(q), any(TS(time.Time{}))))
	fmt.Println(reflect.DeepEqual(H{}, H{TS(time.Time{})}), H{} == H{TS(time.Time{})})
}
