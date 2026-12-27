// Predeclared types keep their identity after a host type's fields were listed.
package main

import (
	"fmt"
	"reflect"
	"time"
)

func main() {
	tt := reflect.TypeOf(time.Time{})
	for i := range tt.NumField() {
		fmt.Println(tt.Field(i).Type)
	}
	a := map[string]int64{}
	et := reflect.TypeOf(a).Elem()
	v := reflect.New(et).Elem()
	v.SetInt(42)
	reflect.ValueOf(a).SetMapIndex(reflect.ValueOf("a"), v)
	fmt.Println(reflect.DeepEqual(a, map[string]int64{"a": 42}), a["a"] == 42, any(a["a"]) == any(int64(42)))
	fmt.Println(v.Interface() == any(int64(42)), reflect.ValueOf(int64(42)).Interface() == v.Interface())
	b := map[string]int64{}
	reflect.ValueOf(b).SetMapIndex(reflect.ValueOf("a"), reflect.ValueOf(42).Convert(et))
	fmt.Println(reflect.DeepEqual(b, map[string]int64{"a": 42}))
	var s struct {
		X int64
		U uint64
	}
	reflect.ValueOf(&s).Elem().Field(0).Set(v)
	u := reflect.New(tt.Field(0).Type).Elem()
	u.SetUint(7)
	reflect.ValueOf(&s).Elem().Field(1).Set(u)
	fmt.Println(any(s.X) == any(int64(42)), any(s.U) == any(uint64(7)), s.U+1)
	l := []int64{}
	l = reflect.Append(reflect.ValueOf(l), v).Interface().([]int64)
	fmt.Println(reflect.DeepEqual(l, []int64{42}), l[0]+1)
	var x any
	reflect.ValueOf(&x).Elem().Set(v)
	fmt.Println(x == any(int64(42)))
	reflect.ValueOf(func(i int64, y any) { fmt.Println(any(i) == any(int64(42)), y == any(int64(42)), i+1) }).Call([]reflect.Value{v, v})
	fmt.Println(reflect.Zero(et).Interface() == any(int64(0)), map[any]int{v.Interface(): 1}[int64(42)])
	z := reflect.New(et)
	*(z.Interface().(*int64)) = 5
	fmt.Println(z.Elem().Int())
}
