package main

import (
	"fmt"
	"net"
)

type ipValue net.IP

func (i *ipValue) String() string { return net.IP(*i).String() }

type S []int
type M map[string]int
type A S
type B M

// A nil slice, map, func or pointer read through a converted pointer has
// the type of the new pointee and converts back.
func main() {
	var ip net.IP
	fmt.Println((*ipValue)(&ip))

	var s S
	a := (*A)(&s)
	fmt.Printf("%T %v %v\n", *a, *a == nil, S(*a) == nil)
	*a = append(*a, 1)
	fmt.Printf("%T %v\n", *a, s)
	var m M
	b := (*B)(&m)
	fmt.Printf("%T %v %v\n", *b, *b == nil, M(*b) == nil)
	var f func()
	type F func()
	g := (*F)(&f)
	fmt.Printf("%T %v\n", *g, *g == nil)
	var p *int
	type P *int
	q := (*P)(&p)
	fmt.Printf("%T %v\n", *q, *q == nil)
}
