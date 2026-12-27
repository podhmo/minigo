// Convert to a predeclared type gives a value equal to one of that type.
package main

import (
	"fmt"
	"reflect"
)

type myInt int

func main() {
	e, a := any(float64(10)), any(10)
	ev, av := reflect.ValueOf(e), reflect.ValueOf(a)
	x := av.Convert(ev.Type()).Interface()
	fmt.Printf("%T %T %v\n", x, e, x == e)
	fmt.Println(ev.Convert(av.Type()).Interface() == a, ev.Type().Size(), av.Type().Size())
	var u any = int32(10)
	w := reflect.ValueOf(a).Convert(reflect.TypeOf(u)).Interface()
	fmt.Printf("%T %v\n", w, w == u)
	fmt.Println(reflect.ValueOf(myInt(3)).Convert(reflect.TypeOf(3)).Interface() == any(3))
	fmt.Println(reflect.ValueOf(2.5).Convert(reflect.TypeOf(float32(1))).Interface() == any(float32(2.5)))
}
