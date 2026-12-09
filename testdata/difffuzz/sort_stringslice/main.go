package main

import (
	"fmt"
	"sort"
)

func main() {
	xs := make(sort.StringSlice, 3)
	xs[0] = "pear"
	xs[1] = "apple"
	xs[2] = "orange"
	sort.Sort(xs)
	fmt.Println(xs)
	fmt.Println(xs.Len(), xs.Less(0, 1))
	xs.Swap(0, 1)
	fmt.Println(xs)
}
