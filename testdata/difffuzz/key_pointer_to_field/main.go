// A pointer to a field or an element is a map key by the variable it refers to.
package main

import (
	"fmt"
	"reflect"
)

type In struct{ X, Y int }
type T struct {
	A   string
	I   In
	Arr [2]int
	P   *In
}

func main() {
	var c T
	c.P = &In{}
	m := map[*string]int{&c.A: 1}
	mi := map[*int]int{&c.I.X: 1, &c.Arr[1]: 2, &c.P.Y: 3}
	fmt.Println(m[&c.A], mi[&c.I.X], mi[&c.I.Y], mi[&c.Arr[1]], mi[&c.Arr[0]], mi[&c.P.Y])
	q := c.P
	p := &c.I
	fmt.Println(mi[&q.Y], mi[&p.X], &p.X == &c.I.X)
	c = T{A: "z", P: q}
	fmt.Println(m[&c.A], mi[&c.I.X], mi[&c.Arr[1]], mi[&c.P.Y], mi[&p.X])
	c.I = In{5, 6}
	fmt.Println(mi[&c.I.X], mi[&p.X], p.X)
	s := []In{{1, 2}, {3, 4}}
	ms := map[any]int{&s[1]: 1, &s[1].Y: 2}
	t := s[1:]
	fmt.Println(ms[&t[0]], ms[&t[0].Y], ms[&s[0]])
	r := map[reflect.Value]int{}
	r[reflect.ValueOf(&c.I.X).Elem()] = 7
	r[reflect.ValueOf(&c.A).Elem()] = 8
	v := reflect.ValueOf(&c).Elem()
	fmt.Println(r[v.Field(1).Field(0)], r[v.Field(0)], r[v.Field(1)], r[v.Field(1).Field(1)])
	c = T{}
	fmt.Println(r[v.Field(1).Field(0)], r[v.Field(0)], r[v.Field(1)])
	fmt.Println(r[reflect.ValueOf(&c.A).Elem()], v.Field(0) == reflect.ValueOf(&c.A).Elem())
}

type Z struct {
	z [0]int
	e struct{}
	n int
}
type Emb struct {
	In
	*T
	k int
}
type K struct {
	p *int
	q *string
}

func init() {
	e := &Emb{T: &T{P: &In{}}}
	m := map[any]int{&e.X: 1, &e.A: 2, &e.P.X: 3, &e.In: 4, &e.k: 5, e: 6, &e.T: 7, e.T: 8}
	in := &e.In
	pt := e.T
	fmt.Println(m[&in.X], m[&e.In.X], m[&pt.A], m[&e.T.A], m[&pt.P.X], m[in], m[&e.k], m[e], m[&e.T], m[pt], len(m))
	arr := [3]int{1, 2, 3}
	ma := map[*int]int{&arr[1]: 1}
	sl := arr[1:]
	fmt.Println(ma[&sl[0]], ma[&arr[0]])
	arr = [3]int{}
	fmt.Println(ma[&arr[1]])
	mk := map[K]int{{&e.X, &e.A}: 1}
	fmt.Println(mk[K{&in.X, &pt.A}], mk[K{&e.X, nil}], mk[K{&e.k, &pt.A}])
	mp := map[[2]*int]bool{{&arr[0], &e.X}: true}
	fmt.Println(mp[[2]*int{&arr[0], &in.X}], mp[[2]*int{&e.X, &arr[0]}])
	b := []byte("abc")
	mb := map[*byte]int{&b[2]: 1}
	c := b[1:]
	fmt.Println(mb[&c[1]], mb[&b[0]])
	ch := make(chan int)
	var ro <-chan int = ch
	mc := map[any]int{ch: 1, ro: 2}
	mr := map[<-chan int]int{ro: 3}
	fmt.Println(mc[ch], mc[ro], mr[ch], len(mc))
	delete(m, &in.X)
	_, ok := m[&e.X]
	fmt.Println(len(m), ok)
	for p := range ma {
		*p = 9
	}
	fmt.Println(arr)
	pp := &pt
	mpp := map[**T]int{&pt: 1}
	fmt.Println(mpp[pp], mpp[&e.T])
	x := &*in
	fmt.Println(m[x], map[*In]int{&(*in): 1}[&e.In])
	fs := []func(){}
	_ = fs
	es := []Emb{{k: 1}, {k: 2}}
	mes := map[*int]int{}
	for i := range es {
		mes[&es[i].k] = es[i].k
		mes[&es[i].In.Y] = -es[i].k
	}
	es[0], es[1] = es[1], es[0]
	for i := range es {
		p := &es[i]
		fmt.Println(mes[&p.k], mes[&p.Y])
	}
}
