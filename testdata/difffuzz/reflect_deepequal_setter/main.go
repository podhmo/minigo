package main

import (
	"fmt"
	"reflect"
)

type In struct{ X int }
type T struct {
	*In
	Y int
}
type W struct{ P *int }

// A value written through reflect equals the same value written directly.
func main() {
	eq := func(n string, a, b any) { fmt.Println(n, reflect.DeepEqual(a, b)) }
	s := "x"
	p := reflect.New(reflect.TypeOf(s))
	p.Elem().SetString("x")
	eq("new", &s, p.Interface())
	var boxed any = "x"
	eq("*string and *any", p.Interface(), &boxed)
	q := new(string)
	reflect.ValueOf(&q).Elem().Set(p)
	eq("set", &s, q)
	var w W
	i := 3
	f := reflect.ValueOf(&w).Elem().Field(0)
	f.Set(reflect.New(f.Type().Elem()))
	f.Elem().SetInt(3)
	eq("field", W{&i}, w)
	fmt.Println(*w.P)
	m := map[string]*string{}
	reflect.ValueOf(m).SetMapIndex(reflect.ValueOf("a"), p)
	eq("map", map[string]*string{"a": &s}, m)
	in := reflect.New(reflect.TypeOf(In{}))
	eq("struct", &In{}, in.Interface())
	var t T
	reflect.ValueOf(&t).Elem().Field(0).Set(in)
	eq("embedded", T{In: &In{}}, t)
	var sl []*string
	rs := reflect.ValueOf(&sl).Elem()
	rs.Set(reflect.Append(rs, p))
	eq("slice", []*string{&s}, sl)
	eq("made", map[string]int{}, reflect.MakeMap(reflect.TypeOf(map[string]int{})).Interface())
	var a any = 5
	eq("iface", a, reflect.ValueOf(&a).Elem().Interface())
}
