// Pointers to and slices of an array inside another array or a struct
// follow every later store, and values read before a store keep theirs.
package main

import "fmt"

type In struct {
	A [2]int
	N int
}
type T struct {
	A  [2]int
	In In
	M  [2][2]int
	S  []In
	P  *In
}

var g = [2][2]int{{1, 2}, {3, 4}}
var gs = T{A: [2]int{1, 2}}

func elems() {
	arr := [2][2]int{{1, 2}, {3, 4}}
	q := &arr[1][0]
	arr[1][0] = 9
	fmt.Println(*q)
	arr[1] = [2]int{5, 6}
	fmt.Println(*q)
	*q = 7
	fmt.Println(arr)
	arr = [2][2]int{{0, 0}, {8, 8}}
	fmt.Println(*q, q == &arr[1][0])
	v := arr[1][:]
	arr[1] = [2]int{1, 1}
	fmt.Println(v)
	arr[0], arr[1] = arr[1], arr[0]
	fmt.Println(arr, v, *q)

	var d [2][2][2]int
	r := &d[1][1][1]
	w := d[1][1][:]
	d[1] = [2][2]int{{1, 2}, {3, 4}}
	fmt.Println(*r, w)
	d[1][1] = [2]int{5, 6}
	fmt.Println(*r, w)
	p := &d
	t := &(*p)[1][1][0]
	u := &p[1][0][1]
	p[1] = [2][2]int{{10, 20}, {30, 40}}
	fmt.Println(*r, w, *t, *u)
	*p = [2][2][2]int{}
	fmt.Println(*r, w, *t, *u)
}

func fields() {
	s := T{M: [2][2]int{{1, 2}, {3, 4}}, S: []In{{}, {}}, P: &In{}}
	a, b, c, d := &s.A[1], &s.In.A[0], &s.M[1][0], &s.S[1].A[1]
	e := &s.P.A[0]
	v := s.In.A[:]
	oldP, oldS := s.P, s.S
	s.A[1], s.In.A[0], s.M[1][0], s.S[1].A[1], s.P.A[0] = 1, 2, 3, 4, 5
	fmt.Println(*a, *b, *c, *d, *e, v)
	s.In = In{A: [2]int{6, 7}}
	fmt.Println(*b, v)
	s.S[1] = In{A: [2]int{8, 9}}
	fmt.Println(*d)
	*s.P = In{A: [2]int{10, 11}}
	fmt.Println(*e)
	s = T{A: [2]int{12, 13}, In: In{A: [2]int{14, 15}}, M: [2][2]int{{}, {16, 17}}, S: []In{{}, {}}, P: &In{}}
	fmt.Println(*a, *b, *c, *d, *e, v)
	oldP.A[0], oldS[1].A[1] = 18, 19
	fmt.Println(*d, *e, s.P.A[0], s.S[1].A[1])
	ps := &s
	*ps = T{A: [2]int{0, 20}}
	fmt.Println(*a, *b, *c, v)
	*a = 21
	fmt.Println(s.A, ps.A)
}

func values() {
	s := T{A: [2]int{1, 2}, In: In{A: [2]int{3, 4}}}
	old, oldIn, oldA := s, s.In, s.A
	s.In, oldIn = In{}, s.In
	s.A, oldA = [2]int{}, s.A
	fmt.Println(old.A, old.In, oldIn, oldA, s.A, s.In)
	s = old
	x := T{A: [2]int{5, 6}}
	s, x = x, s
	fmt.Println(s.A, x.A)
	xs := []In{{N: 1, A: [2]int{1, 1}}, {N: 2, A: [2]int{2, 2}}}
	q := &xs[0].A[0]
	xs[0], xs[1] = xs[1], xs[0]
	fmt.Println(xs, *q)
	y := xs[0]
	xs[0] = In{N: 3}
	fmt.Println(y, xs, *q)
	set := func() int { s = T{A: [2]int{7, 7}}; return 1 }
	fmt.Println(s.A, set(), s.A)
	m := map[string]In{"k": {A: [2]int{1, 2}}}
	z := m["k"]
	m["k"] = In{}
	fmt.Println(z, m)
	ch := []any{s, s.A}
	s = T{}
	fmt.Println(ch[1], ch[0].(T).A)
	for i, e := range xs {
		xs[1] = In{N: 9}
		fmt.Println(i, e)
	}
	arr := [2]In{{N: 1}, {N: 2}}
	for i, e := range arr {
		arr[1] = In{N: 9, A: [2]int{9, 9}}
		fmt.Println(i, e)
	}
	func(a [2]In) { arr[0] = In{A: [2]int{4, 4}}; fmt.Println(a) }(arr)
	fn := func() T { return s }
	s1 := fn()
	s = T{A: [2]int{1, 1}}
	fmt.Println(s1.A)
}

func globals() {
	q, r := &g[1][1], &gs.A[0]
	g[1] = [2]int{5, 6}
	gs = T{A: [2]int{7, 8}}
	fmt.Println(*q, *r)
	g = [2][2]int{{}, {0, 9}}
	fmt.Println(*q)
}

func main() {
	elems()
	fields()
	values()
	globals()
}
