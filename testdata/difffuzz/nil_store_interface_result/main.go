// nil stored into an interface-typed variable that a call, a field, an index
// or a receive gave its first value is a nil interface.
package main

import (
	"bytes"
	"fmt"
	"io"
)

type rc struct{ n int }

func (r *rc) Close() error { return nil }

type closer interface{ Close() error }
type box struct {
	c  closer
	m  map[string]closer
	s  []closer
	ch chan closer
	fn func() closer
	a  any
}

func (b *box) get() closer { return b.c }

func isNil(f func() bool) { fmt.Println(f()) }

func run(b *box, pick func() *box) {
	a := pick().c
	isNil(func() bool { return a == nil })
	a = nil
	isNil(func() bool { return a == nil })
	c := pick().get()
	c = nil
	isNil(func() bool { return c == nil })
	d := pick().m["a"]
	d = nil
	isNil(func() bool { return d == nil })
	e := pick().s[0]
	e = nil
	isNil(func() bool { return e == nil })
	g := <-pick().ch
	g = nil
	isNil(func() bool { return g == nil })
	h := pick().fn()
	h = nil
	isNil(func() bool { return h == nil })
	i, _ := pick().m["a"]
	i = nil
	isNil(func() bool { return i == nil })
	for _, j := range pick().s {
		j = nil
		isNil(func() bool { return j == nil })
	}
	for _, k := range pick().m {
		k = nil
		isNil(func() bool { return k == nil })
	}
	l := pick().a
	l = nil
	isNil(func() bool { return l == nil })
	open := func() (io.Reader, error) { return &bytes.Buffer{}, nil }
	r, _ := open()
	r = nil
	isNil(func() bool { return r == nil })
	p := func() *rc { return &rc{} }
	q := p()
	q = nil
	isNil(func() bool { return any(q) == nil })
	isNil(func() bool { return q == nil })
}

func main() {
	x := &rc{}
	b := &box{c: x, m: map[string]closer{"a": x}, s: []closer{x}, ch: make(chan closer, 1), fn: func() closer { return x }, a: x}
	b.ch <- x
	run(b, func() *box { return b })
}
