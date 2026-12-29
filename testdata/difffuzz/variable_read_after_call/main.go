package main

import "fmt"

type A [2]int

func set(p *A) error          { p[0] = 7; return nil }
func inc(p *int) int          { *p += 10; return *p }
func named() (a A, err error) { return a, set(&a) }
func local() (A, error)       { var a A; return a, set(&a) }
func ints() (int, int)        { x := 1; return x, inc(&x) }
func expr() (int, int)        { x := 1; return x + 1, inc(&x) }
func three() (int, int, int)  { x := 1; return x, inc(&x), x }

type S struct{ n int }

func field() (int, int)  { s := S{1}; return s.n, inc(&s.n) }
func fieldp() (int, int) { s := &S{1}; return s.n, inc(&s.n) }
func elem() (int, int)   { s := []int{1}; return s[0], inc(&s[0]) }
func closure() (int, int) {
	x := 1
	f := func() int { x += 5; return x }
	return x, f()
}

var g = 1

func gi() int              { g++; return g }
func global() (int, int)   { return g, gi() }
func str() (string, error) { s := "a"; f := func() error { s = "b"; return nil }; return s, f() }
func iface() (any, int)    { x := 1; return x, inc(&x) }

func main() {
	fmt.Println(named())
	fmt.Println(local())
	fmt.Println(ints())
	fmt.Println(expr())
	fmt.Println(three())
	fmt.Println(field())
	fmt.Println(fieldp())
	fmt.Println(elem())
	fmt.Println(closure())
	fmt.Println(global())
	fmt.Println(str())
	fmt.Println(iface())
	x := 1
	a, b := x, inc(&x)
	fmt.Println(a, b)
	fmt.Println(x, inc(&x))
	y := 1
	s := []int{y, inc(&y)}
	fmt.Println(s, y+inc(&y), y)
	m := struct{ a, b int }{y, inc(&y)}
	fmt.Println(m)
	add := func(p, q int) string { return fmt.Sprint(p, q) }
	fmt.Println(add(y, inc(&y)))
	fmt.Println(y == inc(&y))
	var i any = y
	j, k := i, inc(&y)
	fmt.Println(j, k)
	a, b = y, inc(&y)
	fmt.Println(a, b)
	mm := map[int]int{y: inc(&y)}
	fmt.Println(mm)
	arr := A{y, inc(&y)}
	fmt.Println(arr)
	fmt.Println([]any{y, inc(&y)}...)
}
