// type T time.Time has none of the methods of time.Time.
package main

import (
	"bytes"
	"fmt"
	"reflect"
	"time"
)

type MyT time.Time
type MB bytes.Buffer
type MD time.Duration

func (m MyT) Foo() int { return 1 }
func main() {
	var z MyT
	w := MyT(time.Time{})
	for _, x := range []any{MyT{}, z, w, &z, &w, new(MyT), MB{}, &MB{}, MD(1)} {
		t := reflect.TypeOf(x)
		fmt.Println(t, t.Kind(), t.NumMethod(), reflect.ValueOf(x).NumMethod())
		_, ok := x.(fmt.Stringer)
		_, ok2 := t.MethodByName("String")
		fmt.Println(ok, ok2, t.Implements(reflect.TypeFor[fmt.Stringer]()))
	}
	fmt.Printf("%v %+v %#v\n", MyT{}, MyT{}, MyT{})
	fmt.Println(MD(3))
}
