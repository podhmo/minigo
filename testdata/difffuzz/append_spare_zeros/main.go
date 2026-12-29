package main

import (
	"fmt"
	"reflect"
)

type P struct{ A int }

func main() {
	s := []string{"a"}
	v := reflect.ValueOf(&s).Elem()
	v.Set(reflect.Append(v, reflect.ValueOf("b"), reflect.ValueOf("c")))
	v.SetLen(v.Cap())
	fmt.Printf("%q\n", s)
	t := append([]string{"a", "b"}, "c")
	t = t[:cap(t)]
	fmt.Printf("%q\n", t)
	p := append([]*P(nil), &P{1}, &P{2}, &P{3})
	p = p[:cap(p)]
	for _, x := range p {
		fmt.Println(x == nil)
	}
	q := reflect.Append(reflect.ValueOf(&[]P{{1}, {2}}).Elem(), reflect.ValueOf(P{3}))
	q = q.Slice(0, q.Cap())
	fmt.Println(q)
	q = reflect.AppendSlice(reflect.ValueOf([]P{{1}, {2}}), reflect.ValueOf([]P{{3}}))
	q = q.Slice(0, q.Cap())
	fmt.Println(q)
}
