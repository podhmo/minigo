package main

import (
	"encoding/json"
	"fmt"
	"net/url"
)

type PV struct{ *json.SyntaxError }
type In struct{ json.SyntaxError }
type Out struct{ *In }
type Out2 struct{ In }
type UP struct{ *url.URL }

func try(f func()) {
	defer func() { fmt.Println(recover()) }()
	f()
}

func main() {
	pv := PV{&json.SyntaxError{}}
	q := &pv.Offset
	old := pv.SyntaxError
	pv.SyntaxError = &json.SyntaxError{Offset: 20}
	fmt.Println(*q, q == &old.Offset, q == &pv.SyntaxError.Offset)
	*q = 3
	fmt.Println(old.Offset, pv.Offset)

	o := Out{&In{}}
	r := &o.Offset
	in := o.In
	o.In = &In{json.SyntaxError{Offset: 30}}
	*r = 4
	fmt.Println(in.Offset, o.Offset, r == &in.Offset)
	in.SyntaxError = json.SyntaxError{Offset: 5}
	fmt.Println(*r)

	o2 := Out2{}
	s := &o2.Offset
	o2 = Out2{In{json.SyntaxError{Offset: 6}}}
	fmt.Println(*s, s == &o2.Offset)

	u := UP{&url.URL{}}
	usr := &u.User
	h := &u.Host
	ou := u.URL
	u.URL = &url.URL{Host: "new"}
	*usr = url.User("x")
	*h = "h"
	fmt.Println(ou.User, ou.Host, u.User == nil, u.Host)

	try(func() { var pv PV; _ = &pv.Offset })
	try(func() { var o Out; _ = &o.Offset })
	try(func() { var pv *PV; _ = &pv.Offset })
	try(func() { var pv PV; p := &pv.Offset; *p = 1 })
	try(func() { var pv PV; fmt.Println(pv.Offset) })
	try(func() { var o Out; fmt.Println(o.Offset) })
	try(func() { var o Out; o.Offset = 1 })
	try(func() { var pv PV; pv.Offset = 1 })
	try(func() { var o Out; fmt.Println(o.Error()) })
	arr := []PV{{&json.SyntaxError{Offset: 1}}}
	a := &arr[0].Offset
	arr[0] = PV{&json.SyntaxError{Offset: 2}}
	fmt.Println(*a, arr[0].Offset)
}
