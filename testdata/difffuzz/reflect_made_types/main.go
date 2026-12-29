package main

import (
	"fmt"
	"reflect"
)

func main() {
	empty := struct{}{}
	v := reflect.ValueOf([]string{"a", "b"})
	c := reflect.MakeMap(reflect.MapOf(v.Type().Elem(), reflect.TypeOf(empty)))
	c.SetMapIndex(v.Index(0), reflect.ValueOf(empty))
	x := c.Interface()
	fmt.Printf("%T\n", x)
	m, ok := x.(map[string]struct{})
	fmt.Println(ok, len(m), reflect.DeepEqual(x, map[string]struct{}{"a": {}}))
	_, h := m["a"]
	fmt.Println(h)
	sl := reflect.MakeSlice(reflect.SliceOf(reflect.TypeOf(empty)), 1, 1).Interface()
	_, ok = sl.([]struct{})
	fmt.Println(ok)
	type S struct{ A int }
	s2 := reflect.MakeSlice(reflect.SliceOf(reflect.TypeOf(struct{ A int }{})), 1, 1).Interface()
	_, ok = s2.([]struct{ A int })
	fmt.Println(ok)
	p := reflect.New(reflect.TypeOf(struct{ A int }{})).Interface()
	_, ok = p.(*struct{ A int })
	fmt.Println(ok)
	mk := reflect.ValueOf(map[string]int{"a": 1}).MapKeys()
	mv := reflect.ValueOf(mk)
	r := reflect.MakeSlice(reflect.SliceOf(mv.Type().Elem()), 1, 1)
	r.Index(0).Set(mv.Index(0))
	ks, ok := r.Interface().([]reflect.Value)
	fmt.Println(ok, ks[0], mv.Type())
	t2 := reflect.TypeOf([]reflect.Type{})
	rt := reflect.MakeSlice(reflect.SliceOf(t2.Elem()), 1, 1)
	rt.Index(0).Set(reflect.ValueOf(reflect.TypeOf(0)))
	ts, ok := rt.Interface().([]reflect.Type)
	fmt.Println(ok, ts[0])
	mm := reflect.MakeMap(reflect.MapOf(reflect.TypeOf(""), mv.Type().Elem()))
	_, ok = mm.Interface().(map[string]reflect.Value)
	fmt.Println(ok)
}
