package main

import "fmt"

type A [1]int
type B [1]int
type SA []int
type SB []int
type C struct{ X A }

func main() {
	c := &C{}
	*(*B)(&c.X) = B{2}
	fmt.Println(c.X[0])
	xs := make([]A, 1)
	*(*B)(&xs[0]) = B{3}
	fmt.Println(xs[0][0])
	ys := make([]SA, 1)
	*(*SB)(&ys[0]) = SB{4}
	fmt.Println(ys[0][0])
}
