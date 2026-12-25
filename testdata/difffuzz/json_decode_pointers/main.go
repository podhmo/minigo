// Decoding through pointers an interface or a `,string` field holds writes
// where they point and leaves the pointers themselves alone.
package main

import (
	"encoding/json"
	"fmt"
)

func main() {
	n := 7
	p := &n
	r := struct{ X any }{&p}
	fmt.Println(json.Unmarshal([]byte(`{"X":null}`), &r), p == nil, r.X == any(&p), n)
	fmt.Println(json.Unmarshal([]byte(`{"X":null}`), &r), p == nil, r.X == any(&p))
	fmt.Println(json.Unmarshal([]byte(`{"X":3}`), &r), *p, r.X == any(&p), n)

	p = &n
	var x any = &p
	fmt.Println(json.Unmarshal([]byte("null"), &x), p == nil, x == any(&p))
	fmt.Println(json.Unmarshal([]byte("null"), &x), p == nil, x == any(&p))
	x = &n
	fmt.Println(json.Unmarshal([]byte("null"), &x), x == nil, n)

	p = &n
	pp := &p
	xs := []any{&pp, &n, &p}
	ys := xs
	fmt.Println(json.Unmarshal([]byte("[null,null,null]"), &xs), pp == nil, p == nil, ys[0] == any(&pp), ys[1] == nil, ys[2] == any(&p))

	a := [2]int{1, 2}
	view := a[:]
	s := struct {
		A *[2]int `json:",string"`
		N *int    `json:",string"`
	}{&a, &n}
	fmt.Println(json.Unmarshal([]byte(`{"A":[3,4],"N":"5"}`), &s), a, view, n)
	a[0] = 9
	fmt.Println(view[0], s.A == &a, s.N == &n)

	type st struct{ V int }
	v := st{1}
	q := &v.V
	t := struct {
		S *st `json:",string"`
	}{&v}
	fmt.Println(json.Unmarshal([]byte(`{"S":{"V":6}}`), &t), *q)
	v.V = 8
	fmt.Println(*q, t.S.V)
}
