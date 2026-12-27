package main

import (
	"fmt"
	"net/netip"
	"time"
)

type MT time.Time
type S struct {
	T time.Time
	U uint64
}

func g(a, b any) bool { return a == b }
func main() {
	a, b := time.Time{}, time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC)
	fmt.Println(g(MT(a), MT(b)), g(MT(a), a), g(&a, &a), g(&a, a), g(&a, &b))
	fmt.Println(S{a, 1} == S{b, 1}, g(S{a, 1}, S{b, 1}), g(S{a, 1}, S{b, 2}))
	m := map[S]int{{a, 1}: 1}
	m[S{b, 1}]++
	fmt.Println(len(m), m[S{T: b, U: 1}])
	mm := map[any]int{MT(a): 1, a: 2, S{a, 1}: 3}
	mm[b]++
	mm[MT(b)]++
	mm[S{b, 1}]++
	fmt.Println(len(mm), mm[a])
	p, q := netip.MustParseAddr("1.2.3.4"), netip.Addr{}
	var z netip.Addr
	fmt.Println(g(p, netip.MustParseAddr("1.2.3.4")), g(q, z), g(p, q))
	switch any(a) {
	case b:
		fmt.Println("same")
	default:
		fmt.Println("no")
	}
	k := map[uint64]int{^uint64(0): 1}
	var n uint64 = 1<<64 - 1
	k[n]++
	fmt.Println(len(k), k)
	for kk := range map[time.Time]int{b: 1} {
		fmt.Println(kk.Year(), kk == a)
	}
}
