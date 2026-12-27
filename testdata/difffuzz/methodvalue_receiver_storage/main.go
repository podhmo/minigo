// A method value keeps the receiver it was made with when a pointer, slice or
// interface on the way to it is assigned anew.
package main

import "fmt"

type N int

func (n *N) Inc() { *n++ }

type A struct {
	N N
	R [2]N
}
type E struct{ X N }
type S struct {
	A A
	*E
	In
	P *S
	L []A
}
type In struct{ Y N }

func main() {
	var s S
	f1, f2 := s.A.N.Inc, s.A.R[1].Inc
	s = S{}
	f1()
	f2()
	fmt.Println(s.A)
	s.A = A{N: 5}
	f1()
	f2()
	fmt.Println(s.A)

	p := &S{E: &E{}, L: make([]A, 2)}
	old, e, l := p, p.E, p.L
	g := []func(){p.A.N.Inc, p.A.R[0].Inc, p.X.Inc, p.Y.Inc, p.E.X.Inc, p.L[1].N.Inc, p.L[1].R[1].Inc, (*p).A.N.Inc, (*p).Y.Inc}
	p.E, p.L = &E{100}, make([]A, 2)
	p = &S{E: &E{}, L: make([]A, 2)}
	for _, f := range g {
		f()
	}
	fmt.Println(old.A, *e, old.Y, l, *old.E, old.L, p.A, *p.E, p.Y, p.L)

	old = p
	q := &p.A.N
	r := &p.A.R[1]
	t := &p.L[1].R[0]
	x, y := &p.X, &p.Y
	p = &S{E: &E{}, L: make([]A, 2)}
	*q, *r, *t, *x, *y = 1, 2, 3, 4, 5
	fmt.Println(old.A, old.L, *old.E, old.Y, p.A, p.L, *p.E, p.Y)

	arr := [2]S{}
	h := arr[1].A.N.Inc
	arr = [2]S{}
	h()
	fmt.Println(arr[1].A.N)
	i := 0
	h = arr[i].A.N.Inc
	i = 1
	h()
	fmt.Println(arr[0].A.N, arr[1].A.N)
	m := map[string]*S{"a": {}}
	ma := m["a"]
	h = m["a"].A.N.Inc
	m["a"] = &S{}
	h()
	fmt.Println(ma.A.N, m["a"].A.N)
	s.P = &S{}
	sp := s.P
	h = s.P.A.N.Inc
	k := s.P.Y.Inc
	s.P = &S{}
	h()
	k()
	fmt.Println(sp.A.N, sp.Y, s.P.A.N, s.P.Y)
	go func() {}()
	func() {
		z := &S{}
		z0 := z
		defer func() { fmt.Println(z0.A.N, z.A.N) }()
		defer z.A.N.Inc()
		z = &S{}
	}()
	var bs []byte
	_ = bs
	var b B = B{1}
	w := b.Push
	b = B{7, 8}
	w()
	fmt.Println(b)
}

type B []int

func (b *B) Push() { *b = append(*b, 0) }
