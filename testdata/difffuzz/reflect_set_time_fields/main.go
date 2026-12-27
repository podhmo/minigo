// Setting time.Time and *time.Time fields through reflect.
package main

import (
	"fmt"
	"reflect"
	"time"
)

type T struct {
	D time.Time
	P *time.Time
}

func main() {
	var t T
	v := reflect.ValueOf(&t).Elem()
	for i := 0; i < 2; i++ {
		f := v.Field(i)
		if f.Kind() == reflect.Pointer {
			if f.IsNil() {
				f.Set(reflect.New(f.Type().Elem()))
			}
			f = f.Elem()
		}
		x := f.Addr().Interface()
		p, ok := x.(*time.Time)
		fmt.Printf("%T %v\n", x, ok)
		if ok {
			*p = time.Unix(0, 0).UTC()
		}
		f.Set(reflect.ValueOf(time.Unix(5, 0).UTC()))
	}
	fmt.Println(t.D, *t.P)
	a, b := t.D, t.P
	a = *b
	fmt.Println(a)
}
