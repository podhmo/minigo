package main

import "fmt"

type A [2]int

func (m A) String() string { return "s" }

type plA A

type H struct{ A plA }

func main() {
	fmt.Println(plA(A{5, 6}))
	x := plA(A{5, 6})
	fmt.Println(x)
	var y plA
	y = x
	fmt.Println(y)
	h := H{x}
	fmt.Println(h)
	h.A = x
	fmt.Println(h, h.A)
	y[0] = 3
	fmt.Println(y, x)
	var z plA
	z[1] = 2
	fmt.Println(z)
	w := [2]int(x)
	fmt.Println(w, A(x), [1]plA{x}, *new(plA))
}
