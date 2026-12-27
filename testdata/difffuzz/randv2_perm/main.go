// math/rand/v2.Perm with a power of two, from the global source.
package main

import (
	"fmt"
	"math/rand/v2"
)

func main() {
	fmt.Println(len(rand.Perm(8)), rand.IntN(4) < 4, rand.N(int64(8)) < 8)
	r := rand.New(rand.NewPCG(1, 2))
	fmt.Println(r.Perm(8), r.IntN(100), r.Uint64())
}
