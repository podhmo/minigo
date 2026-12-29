package main

import (
	"errors"
	"fmt"
)

type P struct{ a, b int }
type T struct {
	p P
	s []int
	v any
	e error
}

func inc(p *int) int    { *p += 10; return *p }
func incE(p *int) error { *p += 10; return nil }
func bad() int          { panic("bad") }

func try(name string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println(name, "panic", r)
		}
	}()
	f()
}

type C struct{ n int }

func (c *C) next() int { c.n++; return c.n }
func (c C) get() int   { return c.n }

func results(c C) (int, int, int) { return c.n, c.next(), c.get() }
func cond() (int, bool)           { x := 1; return x, x > 0 && inc(&x) > 5 }
func conv() (float64, int)        { x := 1; return float64(x), inc(&x) }
func neg() (int, int)             { x := 1; return -x, inc(&x) }
func deref() (int, int)           { x := 1; p := &x; return *p, inc(&x) }
func slices() ([]int, int) {
	s := []int{1, 2}
	g := func() int { s = nil; return 1 }
	return s[:1], g()
}
func assertion() (int, int) {
	var v any = 1
	g := func() int { v = 2; return 3 }
	return v.(int), g()
}
func shift() (int64, int) { x := 1; return 1 << x, inc(&x) }
func named() (x int, err error) {
	defer func() { x++ }()
	x = 3
	return x, incE(&x)
}
func mapread() (int, int) {
	m := map[int]int{1: 1}
	g := func() int { m[1] = 9; return 1 }
	return m[1], g()
}
func nested() (P, int) { x := 1; return P{x, 2}, inc(&x) }
func fn() (func() int, int) {
	f := func() int { return 1 }
	g := func() int { f = func() int { return 2 }; return 0 }
	return f, g()
}
func str() (string, int) {
	s := []byte("a")
	g := func() int { s[0] = 'b'; return 0 }
	return string(s), g()
}
func concat() (string, int) {
	s := "a"
	g := func() int { s = "b"; return 0 }
	return s + "x", g()
}
func iface() (error, int) {
	e := errors.New("a")
	g := func() int { e = errors.New("b"); return 0 }
	return e, g()
}
func length() (int, int)                          { s := []int{1}; g := func() int { s = nil; return 0 }; return len(s), g() }
func generic[V any](v V, f func(*V) int) (V, int) { return v, f(&v) }

var pkg, pkgN = 5, func() int { return 6 }()

func main() {
	fmt.Println(results(C{}))
	fmt.Println(cond())
	fmt.Println(conv())
	fmt.Println(neg())
	fmt.Println(deref())
	fmt.Println(slices())
	fmt.Println(assertion())
	fmt.Println(shift())
	fmt.Println(named())
	fmt.Println(mapread())
	fmt.Println(nested())
	f, _ := fn()
	fmt.Println(f())
	fmt.Println(str())
	fmt.Println(concat())
	fmt.Println(iface())
	fmt.Println(length())
	fmt.Println(generic(1, inc))
	fmt.Println(pkg, pkgN)
	y := 1
	fmt.Println(map[int]int{y: inc(&y), y + 1: inc(&y)})
	fmt.Println(map[int]int{1: y, 2: inc(&y), 3: y})
	fmt.Println(map[string]int{fmt.Sprint(y): inc(&y), "b": y})
	fmt.Println(T{p: P{y, inc(&y)}, s: []int{y, inc(&y)}, v: y, e: incE(&y)})
	fmt.Println([]P{{y, 1}, {inc(&y), y}, {a: y}})
	fmt.Println([...]int{2: y, 0: inc(&y)})
	fmt.Println([]*P{{y, 1}, {inc(&y), 2}}[0].a)
	var a, b = y, inc(&y)
	fmt.Println(a, b)
	var c, d any = y, inc(&y)
	fmt.Println(c, d)
	s := []int{1, 2, 3}
	i := 0
	i = 0
	s[i], s[i+1] = s[i+1], s[i]
	fmt.Println(s)
	try("index", func() { a, b := s[y], bad(); fmt.Println(a, b) })
	try("lit", func() { fmt.Println([]int{s[y], bad()}) })
	try("div", func() { z := 0; a, b := 1/z, bad(); fmt.Println(a, b) })
	try("slice", func() { a, b := s[y:], bad(); fmt.Println(a, b) })
	try("map", func() { fmt.Println(map[int]int{s[y]: bad()}) })
	try("nilp", func() { var p *P; fmt.Println(P{p.a, bad()}) })
	ch := make(chan int, 2)
	ch <- 1
	ch <- 2
	r1, r2 := <-ch, <-ch
	fmt.Println(r1, r2)
	e, g := y, func() int { return inc(&y) }()
	fmt.Println(e, g)
	arr := [2]int{1, 2}
	h := func() int { arr[0] = 9; return 0 }
	arr2, n := arr, h()
	fmt.Println(arr2, n)
	st := struct {
		a [2]int
		n int
	}{arr, h()}
	fmt.Println(st)
}
