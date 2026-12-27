// A time.Time made by reflect.New compares equal to another of the same instant.
package main

import (
	"fmt"
	"net/netip"
	"reflect"
	"time"
)

type R struct {
	P *time.Time
	V time.Time
}

func main() {
	w := time.Date(2016, 12, 6, 19, 9, 5, 0, time.UTC)
	p := reflect.New(reflect.TypeOf(w)).Interface().(*time.Time)
	*p = w
	fmt.Println(w == *p, *p == w, reflect.DeepEqual(w, *p), reflect.DeepEqual(&w, p))
	q := reflect.New(reflect.TypeOf(w)).Interface().(*time.Time)
	q.UnmarshalText([]byte("2016-12-06T19:09:05Z"))
	fmt.Println(w == *q, *q == w, reflect.DeepEqual(w, *q), reflect.DeepEqual(&w, q))
	a := *q
	fmt.Println(a == w, a == *q, *q == *q, *q == *p)
	var x any = *q
	fmt.Println(x == any(w), x == *q)
	m := map[time.Time]int{w: 1}
	fmt.Println(m[*q], m[a])
	var r R
	r.P = q
	r.V = *q
	fmt.Println(*r.P == w, r.V == w, r.V == *r.P, reflect.DeepEqual(r.V, w), r == R{q, w})
	n := netip.MustParseAddr("1.2.3.4")
	u := reflect.New(reflect.TypeOf(n)).Interface().(*netip.Addr)
	u.UnmarshalText([]byte("1.2.3.4"))
	fmt.Println(*u == n, reflect.DeepEqual(*u, n))
	fmt.Printf("%+v %+v\n", struct{ t time.Time }{w}, struct{ t time.Time }{*q})
}
