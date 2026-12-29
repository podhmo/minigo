package main

import (
	"fmt"

	"github.com/podhmo/minigo/testdata/difffuzz/foreign_method_value_order/lib"
)

type S struct{ lib.Counter }

// The method value of a type of another package changes its variable.
func main() {
	var c lib.Counter
	bump := c.Increment
	fmt.Println(c, bump())
	var s S
	up := s.Increment
	fmt.Println(s.Counter, up(), s.Counter)
	fmt.Println(s, up())
	p := &c
	next := p.Increment
	fmt.Println(*p, next())
}
