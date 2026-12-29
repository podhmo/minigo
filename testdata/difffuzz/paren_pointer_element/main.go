package main

import "fmt"

type T struct {
	a [](*int)
	m map[string](*int)
	c chan (*int)
	p *(*int)
	f func(*int) *int
	n (*int)
}

func main() {
	var t T
	fmt.Printf("%#v %T %T %T %T %T %T\n", make([](*int), 1), t.a, t.m, t.c, t.p, t.f, t.n)
	fmt.Printf("%v %v\n", t.m["x"] == nil, make([](*int), 2)[1] == nil)
	x := new((*int))
	fmt.Println(*x == nil)
	fmt.Printf("%#v\n", [2](*int){})
	fmt.Printf("%#v\n", make([]([]int), 1))
	var e any = [](*int){nil}
	_, ok := e.([]*int)
	fmt.Println(ok)
}
