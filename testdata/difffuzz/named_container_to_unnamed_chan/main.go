package main

import "fmt"

type V interface{ S() string }
type C chan V
type S []int
type M map[string]int
type F func() int

func (c C) S() string { return "" }

func get(v V) chan V {
	if c, ok := v.(C); ok {
		return (chan V)(c)
	}
	return nil
}
func get2(v V) chan V {
	if c, ok := v.(C); ok {
		return c
	}
	return nil
}
func s2(s S) []int             { return s }
func m2(m M) map[string]int    { return m }
func f2(f F) func() int        { return f }
func ro(c chan int) <-chan int { return c }

func main() {
	ch := make(chan V)
	fmt.Println(any(ch) == any(get(C(ch))), any(ch) == any(get2(C(ch))), any(C(ch)) == any(ch), V(C(ch)) == V(C(ch)))
	fmt.Printf("%T %T %T %T %T\n", get(C(ch)), get2(C(ch)), s2(S{1}), m2(M{}), f2(func() int { return 1 }))
	c := make(chan int)
	fmt.Println(any(ro(c)) == any(c), any(ro(c)) == any(ro(c)))
	fmt.Printf("%T\n", ro(c))
}

func init() {
	fmt.Printf("%T %T %T\n", s2(S([]int{1})), m2(M(map[string]int{})), f2(F(func() int { return 1 })))
	var x []int = S([]int{1})
	var y chan V = C(make(chan V))
	fmt.Printf("%T %T\n", x, y)
	type T struct{ c chan V }
	t := T{C(y)}
	fmt.Printf("%T %v\n", t.c, any(t.c) == any(y))
	m := map[any]int{y: 1}
	fmt.Println(m[(chan V)(C(y))], m[C(y)])
	a := []chan V{C(y)}
	fmt.Printf("%T\n", a[0])
	a = append(a, C(y))
	fmt.Printf("%T\n", a[1])
	type A [2]int
	fmt.Println(any([2]int(A{1, 2})) == any([2]int{1, 2}), any(A{1, 2}) == any([2]int{1, 2}))
}

type P *int

func init() {
	i := 1
	p := P(&i)
	var q *int = p
	fmt.Printf("%T %T %v %v\n", p, q, any(p) == any(q), any(q) == any(&i))
	m := map[any]int{p: 1, q: 2, &i: 3}
	fmt.Println(len(m), m[p], m[q])
	type I int
	r := (*I)(&i)
	type PI *I
	var s *I = PI(r)
	fmt.Printf("%T %v %v\n", s, *s, any(s) == any(r))
	mp := map[*int]int{p: 1}
	fmt.Println(mp[q], mp[&i])
}
