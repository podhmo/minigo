// reflect.Value compares with == by the value it refers to.
package main

import (
	"fmt"
	"reflect"
)

func main() {
	v := reflect.ValueOf(nil)
	w := reflect.ValueOf(nil)
	fmt.Println(v == w)
	fmt.Println(v == reflect.Value{})
	var a, b any = v, w
	fmt.Println(a == b)
	x := 1
	p, q := reflect.ValueOf(&x), reflect.ValueOf(&x)
	fmt.Println(p == q, any(p) == any(q))
	u := p
	fmt.Println(u == p)
}

func init() {
	z := reflect.Zero(reflect.TypeOf(reflect.Value{})).Interface()
	fmt.Printf("%T\n", z)
	zz, ok := z.(reflect.Value)
	fmt.Println(ok, zz.IsValid())
	n := reflect.New(reflect.TypeOf(reflect.Value{})).Elem().Interface()
	fmt.Println(z == n, zz == reflect.Value{}, zz == n)
	fmt.Println(reflect.ValueOf(reflect.ValueOf(3)).Interface().(reflect.Value).Int())
	var arr [2]reflect.Value
	fmt.Println(arr[0] == zz, arr == [2]reflect.Value{})
}
