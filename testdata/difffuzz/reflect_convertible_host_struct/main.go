// type T time.Time converts to time.Time, whichever type reflect sees first.
package main

import (
	"fmt"
	"reflect"
	"time"
)

type MyT time.Time
type M2 MyT

var tt = reflect.TypeOf(time.Time{})

func main() {
	_ = tt.Kind()
	x := MyT(time.Unix(5, 0).UTC())
	v := reflect.ValueOf(x)
	fmt.Println(v.Type().ConvertibleTo(tt), tt.ConvertibleTo(v.Type()), v.CanConvert(tt), v.Type().AssignableTo(tt), reflect.TypeFor[M2]().ConvertibleTo(tt), reflect.TypeFor[M2]().ConvertibleTo(v.Type()))
	fmt.Println(v.Convert(tt).Interface().(time.Time).Unix())
	fmt.Println(reflect.ValueOf(time.Unix(7, 0)).Convert(v.Type()).Type(), tt.ConvertibleTo(reflect.TypeOf(1)), v.Type().ConvertibleTo(reflect.TypeOf(struct{ A int }{})))
	fmt.Println(reflect.ValueOf(&x).Elem().Convert(tt).Interface() == any(time.Unix(5, 0).UTC()))
}
