// Typed nils stored through reflect in slots that are no interfaces.
package main

import (
	"fmt"
	"reflect"
)

type RM []byte
type H struct {
	A any
	P *int
	S []int
	E error
}
type Er struct{}

func (*Er) Error() string { return "e" }
func main() {
	V := reflect.ValueOf
	var np *int
	var ns []int
	var nm map[string]int
	var ne *Er
	l := []*int{}
	l = reflect.Append(V(l), V(np)).Interface().([]*int)
	fmt.Println(l[0] == nil)
	la := reflect.Append(V([]any{}), V(np), V(ns)).Interface().([]any)
	fmt.Println(la[0] == nil, la[1] == nil)
	m := map[string][]int{}
	V(m).SetMapIndex(V("a"), V(ns))
	fmt.Println(m["a"] == nil)
	ma := map[string]any{}
	V(ma).SetMapIndex(V("a"), V(ns))
	fmt.Println(ma["a"] == nil)
	mk := map[*int]int{}
	V(mk).SetMapIndex(V(np), V(1))
	fmt.Println(mk[nil], len(mk))
	for k := range mk {
		fmt.Println(k == nil)
	}
	V(func(p *int, s []int, m map[string]int, a any, e error) {
		fmt.Println(p == nil, s == nil, m == nil, a == nil, e == nil)
	}).Call([]reflect.Value{V(np), V(ns), V(nm), V(np), V(ne)})
	V(func(ps ...*int) { fmt.Println(ps[0] == nil) }).Call([]reflect.Value{V(np)})
	f := reflect.MakeFunc(reflect.TypeOf(func() (*int, any, error) { return nil, nil, nil }), func([]reflect.Value) []reflect.Value {
		return []reflect.Value{V(np), V(&np).Elem().Convert(reflect.TypeOf((*any)(nil)).Elem()), reflect.Zero(reflect.TypeOf((*error)(nil)).Elem())}
	}).Interface().(func() (*int, any, error))
	a, b, c := f()
	fmt.Println(a == nil, b == nil, c == nil)
	var h H
	hv := V(&h).Elem()
	hv.Field(0).Set(V(np))
	hv.Field(1).Set(V(np))
	hv.Field(2).Set(V(ns))
	hv.Field(3).Set(V(ne))
	fmt.Println(h.A == nil, h.P == nil, h.S == nil, h.E == nil)
	ch := make(chan *int, 2)
	V(ch).Send(V(np))
	fmt.Println(<-ch == nil)
	V(ch).TrySend(V(np))
	fmt.Println(<-ch == nil)
	ca := make(chan any, 2)
	V(ca).Send(V(np))
	fmt.Println(<-ca == nil)
	var x any
	V(&x).Elem().Set(V(ns))
	fmt.Println(x == nil)
	as := reflect.AppendSlice(V([][]int{}), V([][]int{nil})).Interface().([][]int)
	fmt.Println(as[0] == nil)
	it := V(map[string][]int{"a": nil}).MapRange()
	it.Next()
	var o []int
	V(&o).Elem().SetIterValue(it)
	fmt.Println(o == nil)
}
func init() {
	V := reflect.ValueOf
	var np *int
	V(func(ps ...any) { fmt.Println(ps[0] == nil) }).Call([]reflect.Value{V(np)})
	V(func(ps ...*int) { fmt.Println(ps[0] == nil) }).CallSlice([]reflect.Value{V([]*int{nil})})
	mf := reflect.MakeFunc(reflect.TypeOf(func(int, ...*int) {}), func(a []reflect.Value) []reflect.Value {
		fmt.Println(a[1].Index(0).IsNil(), a[1].Interface().([]*int)[0] == nil)
		return nil
	}).Interface().(func(int, ...*int))
	mf(1, nil)
	V(mf).Call([]reflect.Value{V(1), V(np)})
}
