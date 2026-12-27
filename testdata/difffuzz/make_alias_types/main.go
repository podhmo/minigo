// make, new and clear of an alias, also of one that names a host map type.
package main

import (
	"fmt"
	"net/textproto"
)

type Header = textproto.MIMEHeader
type M = map[string]int
type S = []int
type C = chan int

func main() {
	h := make(Header)
	h.Set("a", "b")
	m := make(M, 3)
	m["x"] = 1
	s := make(S, 2)
	c := make(C, 1)
	c <- 1
	fmt.Println(h, m, s, <-c, new(S), *new(M))
	fmt.Printf("%T %T\n", h, m)
	clear(h)
	fmt.Println(len(h))
}
