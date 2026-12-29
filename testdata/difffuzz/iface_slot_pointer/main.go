package main

import "fmt"

type P struct{ x int }

func f(p *any) { *p = 7 }

func main() {
	s := []any{P{1}, 2, 3}
	var q *any = &s[0]
	fmt.Println(*q)
	f(&s[0])
	fmt.Println(s)
	s[1] = P{2}
	r := &s[1]
	f(r)
	fmt.Println(s)
	s[2] = []int{1}
	m := map[*any]int{}
	m[&s[2]] = 1
	s[2] = P{4}
	fmt.Println(m[&s[2]])
}

type N interface{}
type T struct {
	a N
	b fmt.Stringer
}
type St struct{}

func (St) String() string { return "St" }

func init() {
	t := T{P{1}, St{}}
	var q *N = &t.a
	var r *fmt.Stringer = &t.b
	*q = 3
	fmt.Printf("%v %v %T %T\n", t, *r, q, r)
	m := map[any]int{&t.b: 1}
	t.b = St{}
	fmt.Println(m[&t.b])
	z := make([]struct{}, 3)
	zm := map[*struct{}]int{&z[0]: 1}
	fmt.Println(zm[&z[1]])
	var x any = &t.a
	_, ok := x.(*N)
	_, ok2 := x.(*P)
	fmt.Println(ok, ok2)
	t.a = P{1}
	x = &t.a
	_, ok = x.(*N)
	_, ok2 = x.(*P)
	fmt.Println(ok, ok2)
}
