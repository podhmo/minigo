package main

import (
	"fmt"
	"reflect"
)

type A struct {
	X int `a:"1"`
}
type T []struct {
	X int `b:"1"`
}

func main() {
	src := []struct {
		X int `a:"1"`
	}{{1}, {2}}
	var dst []struct {
		X int `b:"1"`
	}
	st, dt := reflect.TypeOf(src), reflect.TypeOf(dst)
	fmt.Println(st.ConvertibleTo(dt), st.AssignableTo(dt))
	r := reflect.ValueOf(src).Convert(dt)
	fmt.Println(r.Type() == dt, r.Len(), r.Type().Elem().Field(0).Tag)
	r.Index(0).Field(0).SetInt(9)
	fmt.Println(src[0].X)
	d := []struct {
		X int `b:"1"`
	}(src)
	d[1].X = 7
	fmt.Println(src, reflect.TypeOf(d).Elem().Field(0).Tag)
	t := T(src)
	t[1].X = 8
	fmt.Println(src, reflect.TypeOf(t))
	r = reflect.ValueOf(src).Convert(reflect.TypeOf(T(nil)))
	fmt.Println(r.Type(), r.Len())
	p := &struct {
		X int `a:"1"`
	}{3}
	q := (*struct {
		X int `b:"1"`
	})(p)
	q.X = 5
	fmt.Println(p.X, reflect.TypeOf(q).Elem().Field(0).Tag)
}
