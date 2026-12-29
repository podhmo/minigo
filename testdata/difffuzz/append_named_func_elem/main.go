package main

import "fmt"

type H func() int

func (h H) X() int { return h() + 1 }

type C chan int

func (c C) L() int { return cap(c) }

type M map[string]int

func (m M) L() int { return len(m) }

func f() int { return 3 }

func main() {
	var hs []H
	hs = append(hs, func() int { return 1 }, f)
	fmt.Println(hs[0].X(), hs[1].X())
	var cs []C
	cs = append(cs, make(chan int, 2), nil)
	fmt.Println(cs[0].L(), cs[1].L())
	ms := append([]M{}, map[string]int{"a": 1}, nil)
	fmt.Println(ms[0].L(), ms[1].L())
	var mn map[string]int
	ms = append(ms, mn)
	fmt.Println(ms[2].L(), ms[2] == nil)
	var is []interface{ X() int }
	is = append(is, hs[0])
	fmt.Println(is[0].X())
	fmt.Printf("%T %T %T\n", hs[0], cs[0], ms[0])
	var as []any
	as = append(as, []byte{1}, map[string]int{}, f)
	fmt.Printf("%T %T %T\n", as...)
}
