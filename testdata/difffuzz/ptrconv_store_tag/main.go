package main

import "fmt"

type W uint

func (w W) M() uint { return uint(w) }

type C struct{ W W }

func main() {
	var w W = 5
	*(*uint)(&w) = 7
	fmt.Println(w.M())

	c := &C{}
	*(*uint)(&c.W) = 8
	fmt.Println(c.W.M())

	xs := make([]W, 1)
	*(*uint)(&xs[0]) = 9
	fmt.Println(xs[0].M())

	xa := [1]W{}
	*(*uint)(&xa[0]) = 10
	fmt.Println(xa[0].M())
}
