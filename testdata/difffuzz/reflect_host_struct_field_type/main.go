// A struct from a bound package has its fields when a script struct holds it.
package main

import (
	"fmt"
	"net/url"
	"reflect"
	"time"
)

type W struct {
	T time.Time
	U url.URL
}

func main() {
	w := W{T: time.Unix(1, 5)}
	v := reflect.ValueOf(w)
	fmt.Println(v.Field(1).NumField())
	fmt.Println(v.Field(0).NumField())
}
func init() {
	t := reflect.TypeFor[W]().Field(0).Type
	for i := range t.NumField() {
		f := t.Field(i)
		fmt.Println(f.Name, f.Type, f.PkgPath, f.IsExported())
	}
	f, ok := t.FieldByName("ext")
	fmt.Println(f.Index, ok)
	_, ok = t.FieldByName("zz")
	fmt.Println(ok)
}
