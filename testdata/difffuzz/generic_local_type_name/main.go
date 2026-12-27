package main

import "fmt"

func C[T any, S ~[]T](cs ...S) S { return cs[0] }
func main() {
	type my []string
	a := my{"x"}
	fmt.Printf("%T\n", C([]my{a}...))
	fmt.Printf("%T\n", C(a))
	fmt.Printf("%T\n", C([]my{a}...))
}
