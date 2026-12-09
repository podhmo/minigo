package main

import "fmt"

type A [1]int
type B [1]int
type C struct{ X A }

func main() {
	c := &C{}
	*(*B)(&c.X) = B{2}
	fmt.Println(c.X[0])
	xs := make([]A, 1)
	*(*B)(&xs[0]) = B{3}
	fmt.Println(xs[0][0])
}
