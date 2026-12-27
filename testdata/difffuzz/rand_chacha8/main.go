package main

import (
	"fmt"
	"math/rand/v2"
)

func main() {
	r := rand.NewChaCha8([32]byte{})
	fmt.Println(r.Uint64())
	b := make([]byte, 5)
	r.Read(b)
	fmt.Println(b)
	x, _ := r.MarshalBinary()
	fmt.Println(string(x[:8]), rand.New(r).IntN(100))
	t := uint64(0)
	for i := 0; i < 2000; i++ {
		t ^= r.Uint64()
	}
	fmt.Println(t)
	r.Seed([32]byte{1, 2, 3})
	fmt.Println(r.Uint64())
}
