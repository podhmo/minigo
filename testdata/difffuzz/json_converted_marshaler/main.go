package main

import (
	"encoding/json"
	"fmt"
)

type S struct {
	V    string `json:"v"`
	Next *S     `json:"next,omitempty"`
}

func (t *S) MarshalJSON() ([]byte, error) {
	type Alt S
	return json.Marshal((*Alt)(t))
}

type tagged struct {
	V    string `json:"other"`
	Next *S     `json:"-"`
}

type L []int

func (l *L) MarshalJSON() ([]byte, error) {
	type plain L
	return json.Marshal((*plain)(l))
}

type N int

func (n *N) MarshalText() ([]byte, error) { return []byte(fmt.Sprintf("n%d", int(*n))), nil }

type M map[string]*S

func (m *M) MarshalJSON() ([]byte, error) {
	type plain M
	return json.Marshal(struct {
		M *plain
		N int
	}{(*plain)(m), len(*m)})
}

type P *S

func main() {
	show := func(x any) {
		b, err := json.Marshal(x)
		fmt.Println(string(b), err)
	}
	s := &S{V: "1", Next: &S{V: "2"}}
	show(s)
	show((*tagged)(s))
	show(P(s))
	l := L{1, 2}
	show(&l)
	n := N(3)
	show(&n)
	show((*int)(&n))
	m := M{"a": s}
	show(&m)
	loop := &S{V: "x"}
	loop.Next = nil
	show([]*S{loop, loop})
	type back struct{ B *back }
	type other back
	b := &back{}
	b.B = b
	_, err := json.Marshal((*other)(b))
	fmt.Println(err != nil)
	k := []int{4}
	show((*L)(&k))
	i := 5
	show((*N)(&i))
}
