package main

import "fmt"

type W uint
type Any interface{}
type P *Any

type C struct{ X Any }

func main() {
	var x Any
	var px P = &x
	*px = W(3)
	_, ok := x.(W)
	fmt.Println(ok)

	c := &C{}
	var pf P = &c.X
	*pf = W(4)
	_, ok = c.X.(W)
	fmt.Println(ok)
}
