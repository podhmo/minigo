package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

type Ints []int
type Strs []string

func main() {
	xs := []int{1, 3, 3, 5, 9}
	for x := 0; x <= 10; x++ {
		fmt.Print(sort.SearchInts(xs, x), " ")
	}
	fmt.Println()
	fmt.Println(sort.SearchInts(nil, 1), sort.SearchInts([]int{}, 1), sort.SearchInts(xs[1:3], 5), sort.SearchInts(Ints(xs), 5), sort.SearchInts(Ints{2, 4}, 3))
	var nilInts []int
	fmt.Println(sort.SearchInts(nilInts, 1), sort.SearchInts(sort.IntSlice(xs), 9), sort.IntSlice(xs).Search(5))
	fmt.Println(sort.SearchInts(xs, 3.0), sort.SearchInts(make([]int, 5), 1), sort.SearchInts(make([]int, 5), 0))
	fmt.Println(sort.SearchInts([]int{5, 1, 4, 2}, 3))
	fs := []float64{math.Inf(-1), -1.5, 0, 2, math.Inf(1)}
	nan := math.NaN()
	fmt.Println(sort.SearchFloat64s(fs, 0), sort.SearchFloat64s(fs, 1), sort.SearchFloat64s(fs, 1e9), sort.SearchFloat64s(fs, nan), sort.SearchFloat64s([]float64{nan, 1, 2}, 1), sort.SearchFloat64s([]float64{nan, nan, 2}, 1), sort.SearchFloat64s([]float64{1, 2}, 2))
	ss := strings.Fields("ant bee cat dog")
	fmt.Println(sort.SearchStrings(ss, "cat"), sort.SearchStrings(ss, "cow"), sort.SearchStrings(Strs(ss), ""), sort.SearchStrings([]string{"a", "é"}, "z"), sort.SearchStrings(sort.StringSlice(ss), "zebra"))
	f := sort.SearchInts
	fmt.Println(f(xs, 9))
	fmt.Printf("%T\n", f)
	i := sort.SearchInts(xs, 4)
	xs = append(xs, 0)
	copy(xs[i+1:], xs[i:])
	xs[i] = 4
	fmt.Println(xs, sort.SearchInts(xs, 4))
	fmt.Printf("%T\n", i)
}
