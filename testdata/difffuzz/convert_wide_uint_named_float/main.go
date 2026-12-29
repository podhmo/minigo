package main

import "fmt"

type D float64
type F float32

func main() {
	z := uint64(1<<63 + 4096)
	w := ^uint(0)
	p := ^uintptr(0)
	fmt.Println(D(z), F(z), D(w), F(w), D(p), float64(z))
	const c = 1<<63 + 5
	type I int64
	type U uint64
	type U3 uint32
	type C complex128
	fmt.Println(I(z), U(z), U3(z), U(D(z)), D(U(z)), F(U(w)), I(U(z)), D(I(z)), C(complex(D(z), 0)))
	for _, u := range []U{1, U(z)} {
		fmt.Println(D(u), float64(u), float32(u), int64(u))
	}

	fmt.Println(D(c))
	var u uint64 = 5
	fmt.Println(D(u), D(u-10))
}
