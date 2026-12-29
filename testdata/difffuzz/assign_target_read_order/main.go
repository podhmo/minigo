package main

import "fmt"

type N struct {
	v    int
	next *N
	arr  [3]int
}

func inc(p *int) int { *p++; return *p }

func two(p *int) (int, error) { *p++; return *p * 10, nil }

func main() {
	s := []int{0, 0, 0, 0}
	i := 0
	s[i] = inc(&i)
	fmt.Println(s, i)
	s[i] += inc(&i)
	fmt.Println(s, i)
	i = 0
	var err error
	s[i], err = two(&i)
	fmt.Println(s, i, err)
	m := map[int]int{}
	i = 0
	m[i] = inc(&i)
	m[i], err = two(&i)
	fmt.Println(m, i)
	a, b := &N{v: 1}, &N{v: 2}
	p := a
	swap := func() int { p = b; return 7 }
	p.v = swap()
	fmt.Println(a.v, b.v)
	p = a
	p.v, i = swap(), 1
	fmt.Println(a.v, b.v)
	p = a
	i, p.v = 5, swap()
	fmt.Println(a.v, b.v, i)
	p = a
	swap2 := func() (int, int) { p = b; return 8, 1 }
	p.v, i = swap2()
	fmt.Println(a.v, b.v, i)
	p = a
	*p, i = N{v: swap()}, 3
	fmt.Println(a.v, b.v)
	p = a
	p.arr[i-1], i = swap(), 0
	fmt.Println(a.arr, b.arr, i)
	p, p.v = b, 100
	fmt.Println(a.v, b.v)
	q := &p
	fr := func() **N { p = a; return q }
	(*fr()).v, p = p.v+1, b
	fmt.Println(a.v, b.v)
	t := s
	grow := func() int { s = []int{9, 9, 9, 9}; return 5 }
	s[0] = grow()
	fmt.Println(s, t)
	s = t
	s[0], s[1] = grow(), 6
	fmt.Println(s, t)
	var x N
	setx := func() int { x = N{v: 3}; return 4 }
	x.arr[0] = setx()
	fmt.Println(x.v, x.arr)
	x.v, x.arr[1] = x.arr[0], setx()
	fmt.Println(x.v, x.arr)
	i = 0
	s[i], s[inc(&i)] = i, inc(&i)
	fmt.Println(s, i)
	ok, z := true, 0
	ok, z = ok && z == 0, inc(&z)
	fmt.Println(ok, z)
	z = 0
	ok, z = z == 0, inc(&z)
	fmt.Println(ok, z)
	z = 0
	fmt.Println(ok || z > 1, inc(&z), z == 0 && true)
	fmt.Println(z == 1 || inc(&z) > 1, z)
	z = 0
	fmt.Println(z == 0 && inc(&z) > 0, z)
	z = 0
	fmt.Println(z, z == 0 && inc(&z) > 0, inc(&z))
	z = 0
	g := func(a bool, b int) string { return fmt.Sprint(a, b) }
	fmt.Println(g(z == 0 && true, inc(&z)), g(z == 1, inc(&z)))
	scopes()
}
func f() int { return 3 }
func scopes() {
	x := 1
	{
		var x, y = 2, x
		fmt.Println(x, y)
	}
	{
		var x, y = f(), x
		fmt.Println(x, y)
	}
	{
		x, y := f(), x
		fmt.Println(x, y)
	}
}
