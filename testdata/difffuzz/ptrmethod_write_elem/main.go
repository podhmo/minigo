package main

import "fmt"

type B []byte

func (b *B) C() { *b = (*b)[1:] }

type N int

func (n *N) I() { *n++ }

type S struct{ v int }

func (s *S) I() { s.v++ }

type A [2]int

func (s *A) I() { s[0]++ }

type M map[string]int

func (m *M) I() { *m = M{"x": 1} }

type it struct {
	b B
	n N
	s S
	a A
	m M
	E
}
type E struct{ e N }
type W struct{ in it }

func (i *it) r() {
	i.b.C()
	i.n.I()
	i.s.I()
	i.a.I()
	i.m.I()
	i.e.I()
	i.E.e.I()
}
func mk() it { return it{b: B{1, 2, 3}} }
func main() {
	x := mk()
	x.b.C()
	x.n.I()
	x.s.I()
	x.a.I()
	x.m.I()
	x.e.I()
	x.E.e.I()
	fmt.Println(x)
	p := &x
	p.b.C()
	p.n.I()
	p.s.I()
	p.a.I()
	p.m.I()
	p.e.I()
	p.E.e.I()
	fmt.Println(*p)
	p.r()
	fmt.Println(x)
	s := []it{mk()}
	s[0].b.C()
	s[0].n.I()
	s[0].s.I()
	s[0].a.I()
	s[0].m.I()
	s[0].e.I()
	s[0].E.e.I()
	fmt.Println(s)
	s[0].r()
	fmt.Println(s)
	a := [1]it{mk()}
	a[0].b.C()
	a[0].n.I()
	a[0].s.I()
	a[0].a.I()
	a[0].m.I()
	a[0].e.I()
	a[0].E.e.I()
	fmt.Println(a)
	m := map[int]*it{1: &x}
	m[1].b = B{1, 2, 3}
	m[1].b.C()
	m[1].n.I()
	m[1].s.I()
	m[1].a.I()
	m[1].m.I()
	m[1].e.I()
	m[1].E.e.I()
	fmt.Println(*m[1])
	w := []W{{mk()}}
	w[0].in.b.C()
	w[0].in.n.I()
	w[0].in.s.I()
	w[0].in.a.I()
	w[0].in.e.I()
	fmt.Println(w)
	f := func() *it { return &x }
	f().n.I()
	f().b.C()
	fmt.Println(x.n, x.b)
	var ns [2]N
	ns[1].I()
	fmt.Println(ns)
	sn := []N{1}
	sn[0].I()
	fmt.Println(sn)
	bs := []B{{1, 2}}
	bs[0].C()
	fmt.Println(bs)
}
