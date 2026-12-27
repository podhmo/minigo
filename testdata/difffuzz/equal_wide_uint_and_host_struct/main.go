package main

import (
	"fmt"
	"math"
	"strconv"
	"time"
)

func f[T comparable](a, b T) bool { return a == b }
func g(a, b any) bool             { return a == b }
func main() {
	n, _ := strconv.ParseUint("ffffffffffffffff", 16, 64)
	u := uint(n)
	fmt.Println(u == uint(math.MaxUint), g(u, uint(math.MaxUint)), f(u, uint(math.MaxUint)), g(n, uint64(math.MaxUint64)), g(uint64(u), n))
	var w uint = math.MaxUint
	var z uint
	z = ^z
	fmt.Println(g(w, u), g(z, u), g(z, w), g(uint(math.MaxUint), z))
	fmt.Println(g(uintptr(math.MaxUint), uintptr(n)), g(u, n))
	m := map[any]int{u: 1}
	m[uint(math.MaxUint)]++
	m[n]++
	fmt.Println(len(m))
	a, b := time.Time{}, time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC)
	fmt.Println(a == b, g(a, b), f(a, b), g(a, a), g(time.Unix(5, 0).UTC(), time.Unix(5, 0).UTC()), g(time.Unix(5, 0).UTC(), time.Unix(5, 0)))
	tm := map[any]int{a: 1}
	tm[b]++
	fmt.Println(len(tm))
	tt := map[time.Time]int{a: 1}
	tt[b]++
	fmt.Println(len(tt))
}
