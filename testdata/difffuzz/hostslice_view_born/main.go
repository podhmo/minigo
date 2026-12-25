// A sort.IntSlice made by a literal, make or append converts and assigns to
// []int over the same array.
package main

import (
	"fmt"
	"sort"
)

type intHeap struct{ sort.IntSlice }

func (h *intHeap) Push(x any) { h.IntSlice = append(h.IntSlice, x.(int)) }
func (h *intHeap) Pop() any {
	n := len(h.IntSlice) - 1
	x := h.IntSlice[n]
	h.IntSlice = h.IntSlice[:n]
	return x
}

func collect(n int) []int {
	s := make(sort.IntSlice, 0, n)
	for i := range n {
		s = append(s, (i*7)%5)
	}
	s.Sort()
	return s
}

func main() {
	s := sort.IntSlice{3, 1, 2}
	y := []int(s)
	y[0] = 7
	s[1] = 8
	fmt.Println(s, y)
	var z []int = s
	s.Sort()
	fmt.Printf("%T %v %v %v\n", z, z, y, s)

	k := sort.StringSlice{2: "c", 0: "z"}
	fmt.Printf("%#v %q %d\n", k, k, len(k))

	m := make(sort.IntSlice, 2, 4)
	w := []int(m[:4])
	m = append(m, 5)
	fmt.Println(w, m, len(m), cap(m))

	var e sort.IntSlice
	fmt.Println(e == nil, append(e) == nil, append(e, []int{}...) == nil)
	e = append(e, 2, 1)
	p := []int(e)
	e.Sort()
	fmt.Printf("%T %v %v\n", e, e, p)

	f := append(sort.Float64Slice(nil), 1, 2)
	fmt.Println(f[0]/2, make(sort.Float64Slice, 2), sort.Float64Slice{1, 2.5})
	fmt.Println(sort.IntSlice{} == nil, len(sort.IntSlice{}))
	fmt.Println(collect(6))

	h := &intHeap{}
	for _, x := range []int{5, 2, 8} {
		h.Push(x)
	}
	h.Swap(0, 1)
	fmt.Println(h.Len(), h.Less(0, 1), h.Pop(), h.IntSlice, *h)

	grid := []sort.IntSlice{{2, 1}, {4, 3}}
	for _, row := range grid {
		sort.Sort(row)
	}
	fmt.Println(grid)
	arr := [3]int{3, 2, 1}
	sort.Sort(sort.IntSlice(arr[:]))
	fmt.Println(arr)
	sp := &s
	(*sp)[0] = -1
	sp.Swap(0, 2)
	fmt.Println(s, z, sp.Len())
}
