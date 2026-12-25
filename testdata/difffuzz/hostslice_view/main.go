// A script []int, []string or []float64 converted or assigned to the slice
// types of the package sort shares its array with the result, in both
// directions.
package main

import (
	"fmt"
	"slices"
	"sort"
)

type sorter interface {
	Len() int
	Less(i, j int) bool
	Swap(i, j int)
}

type holder struct {
	Vals  sort.IntSlice
	Plain []int
}

type byLen struct{ sort.StringSlice }

func (b byLen) Less(i, j int) bool { return len(b.StringSlice[i]) < len(b.StringSlice[j]) }

type desc struct{ sorter }

func (d desc) Less(i, j int) bool { return d.sorter.Less(j, i) }

func bump(s sort.IntSlice)           { s[0] += 100 }
func bumpPlain(s []int)              { s[0] += 1000 }
func asSlice(xs []int) sort.IntSlice { return xs }
func asPlain(s sort.IntSlice) []int  { return s }
func total(xs ...int) (n int) {
	for _, x := range xs {
		n += x
	}
	return n
}

func convert() {
	xs := []int{3, 1, 2}
	sort.IntSlice(xs).Sort()
	fmt.Println("method Sort", xs)

	xs = []int{3, 1, 2}
	sort.Sort(sort.IntSlice(xs))
	fmt.Println("sort.Sort", xs)

	ss := []string{"b", "c", "a"}
	sort.Sort(sort.StringSlice(ss))
	fmt.Println("strings", ss)

	fs := []float64{2.5, 1, 1.5}
	sort.Float64Slice(fs).Sort()
	fmt.Println("floats", fs)

	s := sort.IntSlice(xs)
	s[0] = 9
	xs[1] = 8
	fmt.Println("writes", xs, s, len(s), cap(s))

	back := []int(s)
	back[2] = 7
	fmt.Println("back", xs, s, back)
	fmt.Printf("%T %T %v %#v %d\n", s, back, s, s, s)
}

func assign() {
	xs := []int{3, 1, 2}
	var s sort.IntSlice = xs
	s[0] = 9
	s.Sort()
	fmt.Println("var", xs, s)
	s = xs[1:]
	s[0] = -1
	fmt.Println("reslice", xs, s)

	var plain []int = s
	plain[1] = -2
	fmt.Println("plain", xs, s, plain)

	bump(xs)
	bumpPlain(s)
	fmt.Println("args", xs)
	asSlice(xs)[2] = 5
	asPlain(s)[0] = 6
	fmt.Println("results", xs)

	h := holder{Vals: xs, Plain: s}
	h.Vals[0], h.Plain[0] = 1, 2
	h.Vals.Swap(0, 2)
	fmt.Println("fields", xs, h)
	h.Vals = nil
	h.Plain = h.Vals
	fmt.Println("nil", h.Vals == nil, h.Plain == nil, len(h.Vals), h.Vals.Len())

	m := map[string]sort.IntSlice{"a": xs}
	m["a"][0] = 42
	all := []sort.IntSlice{xs, xs[:1]}
	all[1][0]++
	ch := make(chan sort.IntSlice, 1)
	ch <- xs
	(<-ch)[1] = 77
	fmt.Println("containers", xs, m, all)
}

func methods() {
	xs := []int{3, 1, 2}
	s := sort.IntSlice(xs)
	s.Swap(0, 1)
	fmt.Println(s.Len(), s.Less(0, 1), s.Less(1, 0), xs)

	sortLater := s.Sort
	xs[0] = 10
	sortLater()
	fmt.Println("method value", xs, s.Search(3))
	sort.IntSlice.Swap(s, 0, 2)
	fmt.Println("method expr", xs)

	var i sorter = sort.IntSlice(xs)
	i.Swap(0, 1)
	fmt.Println("iface", i.Len(), i.Less(0, 1), xs)
	var a any = s
	if v, ok := a.(sort.IntSlice); ok {
		v[0] = 11
	}
	_, isPlain := a.([]int)
	_, isSorter := a.(sorter)
	fmt.Println("assert", xs, isPlain, isSorter)
	switch v := a.(type) {
	case []int:
		fmt.Println("plain", v)
	case sort.IntSlice:
		v[1] = 12
		fmt.Println("IntSlice", xs)
	}

	words := []string{"ccc", "a", "bb"}
	sort.Sort(byLen{words})
	fmt.Println("embedded", words)
	sort.Sort(desc{sort.StringSlice(words)})
	fmt.Println("desc", words)

	nan := []float64{2, 0, 1}
	nan[1] = nan[1] / nan[1]
	f := sort.Float64Slice(nan)
	fmt.Println(f.Less(1, 0), f.Less(0, 1), f.Less(1, 1), f.Less(2, 0))
	f.Sort()
	fmt.Println(nan)
}

func builtins() {
	xs := make([]int, 2, 5)
	s := append(sort.IntSlice(xs), 4)
	s[0] = 1
	fmt.Printf("%T %v %v %v %d %d\n", s, s, xs, xs[:3], len(s), cap(s))
	s = append(s, 5, 6, 7)
	s[1] = 99
	fmt.Println("grown", s, xs)

	n := copy(sort.IntSlice(xs), []int{7, 8, 9})
	fmt.Println("copy", n, xs)
	fmt.Println("spread", total(sort.IntSlice(xs)...))
	for i, x := range sort.IntSlice(xs) {
		fmt.Print(i, "=", x, " ")
	}
	fmt.Println()
	clear(sort.IntSlice(xs)[:1])
	fmt.Println("clear", xs)

	slices.Reverse(sort.IntSlice(xs))
	c := slices.Clone(sort.IntSlice(xs))
	c[0] = -5
	fmt.Printf("%T %v %v %v\n", c, c, xs, slices.Max(sort.IntSlice(xs)))
	sort.Slice(sort.IntSlice(xs), func(i, j int) bool { return xs[i] < xs[j] })
	fmt.Println("sort.Slice", xs)
	sort.Ints(sort.IntSlice(xs))
	fmt.Println(sort.SearchInts(sort.IntSlice(xs), 8))
	p := &sort.IntSlice(xs)[1]
	*p = 55
	fmt.Println("pointer", xs)
	f := append(sort.Float64Slice([]float64{1.5}), 2)
	fmt.Println(f[1]/4, f)
}

func outOfRange() {
	defer func() { fmt.Println("recovered:", recover()) }()
	sort.IntSlice([]int{1}).Swap(0, 3)
}

func main() {
	convert()
	assign()
	methods()
	builtins()
	outOfRange()
}
