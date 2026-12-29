package main

import (
	"fmt"
	"reflect"
)

type NA any
type NI interface{ M() }
type T struct {
	A NA
	L []NA
	M map[NA]any
	N map[string]NA
	I NI
}
type X int

func (X) M()     {}
func show(v any) { fmt.Printf("%T %v\n", v, v) }
func main() {
	var nv NA
	v := reflect.ValueOf(&nv).Elem()
	fmt.Println(v.Kind(), v.Type(), v.IsNil(), v.NumMethod())
	v.Set(reflect.ValueOf([]byte{1}))
	show(nv)
	fmt.Println(v.Elem().Type(), v.Elem().Kind(), v.IsNil())
	v.Set(reflect.ValueOf("a"))
	show(nv)
	fmt.Println(v.Interface() == "a", v.Elem().Comparable(), v.Comparable())
	v.Set(reflect.ValueOf(uint64(3)))
	show(nv)
	v.SetZero()
	fmt.Println(nv == nil, v.IsNil())
	var t T
	tv := reflect.ValueOf(&t).Elem()
	tv.Field(0).Set(reflect.ValueOf(3))
	show(t.A)
	s := reflect.MakeSlice(tv.Field(1).Type(), 2, 2)
	s.Index(0).Set(reflect.ValueOf("x"))
	tv.Field(1).Set(s)
	show(t.L[0])
	show(t.L)
	m := reflect.MakeMap(tv.Field(2).Type())
	k := reflect.New(m.Type().Key()).Elem()
	k.Set(reflect.ValueOf("k"))
	fmt.Println(k.Comparable(), k.Kind(), k.Elem().Kind(), k.Elem().Type())
	m.SetMapIndex(k, reflect.ValueOf(1))
	tv.Field(2).Set(m)
	show(t.M)
	_, ok := t.M["k"]
	fmt.Println(ok)
	for k := range t.M {
		show(k)
	}
	for _, k := range m.MapKeys() {
		fmt.Println(k.Kind(), k.Type(), k.Elem().Type(), k.Interface())
	}
	m = reflect.MakeMap(tv.Field(3).Type())
	e := reflect.New(m.Type().Elem()).Elem()
	e.Set(reflect.ValueOf([]int{1}))
	m.SetMapIndex(reflect.ValueOf("k"), e)
	tv.Field(3).Set(m)
	show(t.N["k"])
	e.Set(reflect.ValueOf([]int{1}))
	fmt.Println(e.Comparable())
	tv.Field(4).Set(reflect.ValueOf(X(1)))
	show(t.I)
	fmt.Println(tv.Field(4).Elem().Type(), tv.Field(4).NumMethod())
	n := reflect.New(reflect.TypeFor[NA]())
	n.Elem().Set(reflect.ValueOf(X(2)))
	show(*n.Interface().(*NA))
	show(n.Elem().Interface())
	fmt.Println(n.Elem().Elem().Type())
	var a NA = NA(5)
	show(a)
	show(NA("x"))
	b := NA([]int{1})
	show(b)
	switch b.(type) {
	case []int:
		fmt.Println("ints")
	default:
		fmt.Println("?")
	}
	fmt.Println(reflect.DeepEqual(nv, any(nil)), reflect.DeepEqual(a, 5), reflect.ValueOf(a).Kind())
	cv := reflect.ValueOf(7).Convert(reflect.TypeFor[NA]())
	fmt.Println(cv.Kind(), cv.Type(), cv.Elem().Type())
	show(cv.Interface())
	func() { defer func() { fmt.Println(recover()) }(); m := map[NA]any{}; m[[]int{1}] = 2 }()
}
