package main

import "fmt"

type W uint
type nat []W

func main() {
	z := nat{1, 2}
	y := make([]W, 1)
	y = z[:1]
	fmt.Printf("%T\n", y)
	y = z
	fmt.Printf("%T\n", y)
	m := make(map[string]W)
	type M map[string]W
	m = M{}
	fmt.Printf("%T\n", m)
	n := new([]W)
	*n = z
	fmt.Printf("%T\n", *n)
	a := append([]W(nil), 1)
	a = z
	fmt.Printf("%T\n", a)
	c := y[:0]
	c = z
	fmt.Printf("%T\n", c)
	for _, d := range [][]W{{1}} {
		d = z
		fmt.Printf("%T\n", d)
	}
}
