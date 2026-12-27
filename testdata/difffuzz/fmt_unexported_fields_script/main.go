// fmt calls no method of a value in an unexported field: script types.
package main

import (
	"errors"
	"fmt"
	"time"
)

type S int

func (s S) String() string { return "S!" }

type E struct{ n int }

func (e *E) Error() string { return "E!" }

type G struct{ X int }

func (g G) GoString() string { return "G!" }

type T struct {
	a   S
	A   S
	Err error
	g   G
	Gg  G
	l   []S
	L   []S
	m   map[S]S
	in  struct{ B S }
	p   *S
	i   any
}

func main() {
	s := S(1)
	t := T{1, 1, errors.New("y"), G{1}, G{2}, []S{1}, []S{1}, map[S]S{1: 2}, struct{ B S }{3}, nil, S(4)}
	_ = s
	fmt.Printf("%v\n%+v\n%#v\n%s\n%d\n", t, t, t.g, t, t.in)
	fmt.Printf("%#v\n", struct {
		g G
		G G
	}{G{1}, G{2}})
	fmt.Println(struct{ t time.Month }{3}, struct {
		T time.Month
		E error
	}{3, nil})
	fmt.Println([]struct{ t time.Month }{{3}}, map[string]struct{ d time.Duration }{"a": {5}}, &struct{ d time.Duration }{7})
	fmt.Printf("%s %d %x %q\n", struct{ d time.Duration }{7}, struct{ d time.Duration }{7}, struct{ d time.Duration }{17}, struct{ d []byte }{[]byte("ab")})
	fmt.Printf("%5v|%-8v|%08.3f\n", struct{ d time.Duration }{7}, struct{ d time.Duration }{7}, struct{ f float64 }{1.5})
}
