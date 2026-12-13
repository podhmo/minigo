package main

import (
	"fmt"
	"math/rand"
)

func main() {
	v := rand.Intn(100)
	fmt.Println(v >= 0 && v < 100)
	p := rand.Perm(5)
	seen := map[int]bool{}
	ok := len(p) == 5
	for _, x := range p {
		ok = ok && x >= 0 && x < 5 && !seen[x]
		seen[x] = true
	}
	fmt.Println(ok)
	r := rand.New(rand.NewSource(2))
	fmt.Println(r.Intn(100))
	fmt.Println(r.Perm(5))
}
