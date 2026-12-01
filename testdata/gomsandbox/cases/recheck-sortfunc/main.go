package main

import (
	"fmt"
	"slices"
)

type item struct {
	Name string
	N    int
}

func main() {
	xs := []item{{"b", 2}, {"a", 3}, {"c", 1}}
	slices.SortFunc(xs, func(a, b item) int {
		if a.N < b.N {
			return -1
		}
		if a.N > b.N {
			return 1
		}
		return 0
	})
	fmt.Println(xs)
}
