// A struct field of type reflect.Value, seen through reflect, and the
// zero StructField a failed lookup returns.
package main

import (
	"fmt"
	"reflect"
)

type T struct {
	V, Zero reflect.Value
	T       reflect.Type
	U8      uint8
	U64     uint64
}

func main() {
	v := reflect.ValueOf(&T{V: reflect.ValueOf(0)}).Elem()
	for i := range v.NumField() {
		f := v.Field(i)
		fmt.Println(f.Type(), f.IsZero(), f.Kind(), f.CanInterface())
	}
	fmt.Println(v.Field(0).NumField(), v.Field(1).NumField())
	v.Field(3).SetUint(0)
	v.Field(4).Set(reflect.ValueOf(0).Convert(v.Field(4).Type()))
	fmt.Println(v.Field(3).IsZero(), v.Field(4).IsZero())
	f, ok := v.Type().FieldByName("missing")
	fmt.Printf("%q %v\n", f.Name, ok)
	f, ok = v.Type().FieldByNameFunc(func(string) bool { return false })
	fmt.Printf("%q %v\n", f.Name, ok)
}
