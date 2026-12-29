package main

import (
	"fmt"
	"math"
)

type U uint64
type B byte

const big = uint64(1 << 63)

type S struct{ n uint }

func mn[T uint64 | uint | int | U](a, b T) T { return min(a, b) }
func f() uint64                              { return 1 << 63 }

func main() {
	x := uint64(math.MaxUint64)
	y := uint64(7)
	u := U(x)
	fmt.Println(min(x, y), max(x, y), min(x, 3), max(3, x), min(3, x, y), max(y, 3, x))
	fmt.Println(min(big, y), max(big, y), min(big, 3), max(big, 3), max(uint64(3), big))
	fmt.Println(min(u, 5), max(u, 5), min(f(), y), max(f(), y), max(f(), 1<<63+1))
	fmt.Println(mn(x, y), mn(uint(x), 2), mn(u, 4), mn(-1, 2))
	fmt.Println(min(B(200), 100), max(B(200), 100), min(byte(255), 'a'))
	s := S{1 << 63}
	fmt.Println(min(s.n, 1), max(s.n, 1))
	s.n = max(s.n, 5)
	fmt.Printf("%T %v\n", s.n, s.n)
	fmt.Println(min(-1, 2), max(-1.5, 2), min(int8(-3), 1), uint64(max(1<<63, 5)))
	a := []uint64{3, x, 1 << 63}
	m := a[0]
	for _, v := range a {
		m = max(m, v)
	}
	fmt.Printf("%T %v\n", m, m)
	const c = min(uint8(200), 100)
	fmt.Printf("%T %v\n", c, c)
	fmt.Println(min(uintptr(x), 9), min(x>>1+1, 9), max(x-1, x))
}
