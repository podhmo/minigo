package main

import (
	"fmt"
	"time"
)

type A struct{ n int }

func main() {
	var n int
	var a A
	var p *A = &a
	var m map[string]int
	var t time.Time
	var bs []byte
	var is []int
	fmt.Println(fmt.Sscan("1 2", &n, &a))
	{
		c, e := fmt.Sscan("1 2", &n, p)
		fmt.Println(c, e, a)
	}
	{
		c, e := fmt.Sscan("1", &m)
		fmt.Println(c, e, m == nil)
	}
	{
		c, e := fmt.Sscan("1", &t)
		fmt.Println(c, e, t.IsZero())
	}
	{
		c, e := fmt.Sscan("abc", &bs)
		fmt.Println(c, e, string(bs))
	}
	{
		c, e := fmt.Sscan("abc", &is)
		fmt.Println(c, e, is)
	}
	{
		c, e := fmt.Sscan("abc", &p)
		fmt.Println(c, e, p == &a)
	}
	fmt.Println(fmt.Sscan("5", n))
	fmt.Println(fmt.Sscan("5", a))
	var x any
	{
		c, e := fmt.Sscan("5", &x)
		fmt.Println(c, e, x)
	}
}
