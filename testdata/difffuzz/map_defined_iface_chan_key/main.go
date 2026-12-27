package main

import "fmt"

type H any
type C chan int
type HA = H

func main() {
	ch := make(chan int)
	m := map[H]int{ch: 1, C(ch): 2}
	fmt.Println(len(m), m[ch], m[C(ch)])
	n := map[H]int{}
	n[ch] = 3
	n[C(ch)] = 4
	fmt.Println(len(n), n[ch], n[C(ch)])
	delete(n, ch)
	fmt.Println(len(n), n[ch], n[C(ch)])
	_, ok := n[ch]
	fmt.Println(ok)
	p := map[HA]int{ch: 1, C(ch): 2}
	fmt.Println(len(p), p[ch], p[C(ch)])
}
