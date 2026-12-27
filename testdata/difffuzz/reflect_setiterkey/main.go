// SetIterKey and SetIterValue.
package main

import (
	"fmt"
	"reflect"
)

func main() {
	m := map[string]int{"a": 1}
	it := reflect.ValueOf(m).MapRange()
	k := reflect.New(reflect.TypeOf("")).Elem()
	v := reflect.New(reflect.TypeOf(0)).Elem()
	for it.Next() {
		k.SetIterKey(it)
		v.SetIterValue(it)
		fmt.Println(k, v)
	}
	var e any
	ev := reflect.ValueOf(&e).Elem()
	it.Reset(reflect.ValueOf(m))
	for it.Next() {
		ev.SetIterKey(it)
		fmt.Println(e)
	}
	var i any = 3
	pi := &i
	x := reflect.New(reflect.TypeOf(pi)).Elem()
	x.Set(reflect.ValueOf(pi))
	fmt.Println(x.Type(), x.Elem().Elem())
}
