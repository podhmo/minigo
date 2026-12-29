package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
)

type V struct{ json.SyntaxError }
type PV struct{ *json.SyntaxError }
type D struct{ V }
type UU struct{ url.URL }

func main() {
	var v V
	p := &v.Offset
	*p = 3
	fmt.Printf("%T %v\n", p, v.Offset)
	var x any = &v.Offset
	_, ok := x.(*int64)
	fmt.Println(ok, reflect.TypeOf(x))
	pv := PV{&json.SyntaxError{}}
	q := &pv.Offset
	*q = 4
	x = q
	_, ok = x.(*int64)
	fmt.Printf("%T %v %v\n", q, pv.Offset, ok)
	var d D
	r := &d.Offset
	*r = 5
	x = r
	_, ok = x.(*int64)
	fmt.Printf("%T %v %v\n", r, d.V.SyntaxError.Offset, ok)
	pd := &d
	fmt.Printf("%T %v\n", &pd.Offset, &pd.Offset == r)
	var u UU
	fmt.Printf("%T %T %T\n", &u.Host, &u.User, &u.ForceQuery)
	h := &u.Host
	*h = "a"
	x = h
	_, ok = x.(*string)
	fmt.Println(u.Host, ok)
	vs := []V{{}}
	fmt.Printf("%T\n", &vs[0].Offset)
	switch y := any(&vs[0].Offset).(type) {
	case *int64:
		*y = 7
	}
	fmt.Println(vs[0].Offset)
}
