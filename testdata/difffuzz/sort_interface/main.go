// sort.Interface and the functions over it: Reverse, Stable, IsSorted and
// Find, on host slice types, script types and struct embedding.
package main

import (
	"container/heap"
	"fmt"
	"sort"
	"strings"
)

type person struct {
	Name string
	Age  int
}

type byAge []person

func (b byAge) Len() int           { return len(b) }
func (b byAge) Less(i, j int) bool { return b[i].Age < b[j].Age }
func (b byAge) Swap(i, j int)      { b[i], b[j] = b[j], b[i] }

// table sorts through a pointer receiver.
type table struct {
	rows  []string
	swaps int
}

func (t *table) Len() int           { return len(t.rows) }
func (t *table) Less(i, j int) bool { return t.rows[i] < t.rows[j] }
func (t *table) Swap(i, j int) {
	t.rows[i], t.rows[j] = t.rows[j], t.rows[i]
	t.swaps++
}

// byName overrides one method of the embedded interface value.
type byName struct {
	sort.Interface
	people []person
}

func (b byName) Less(i, j int) bool { return b.people[i].Name < b.people[j].Name }

type maxHeap struct{ sort.IntSlice }

func (h maxHeap) Less(i, j int) bool { return sort.Reverse(h.IntSlice).Less(i, j) }
func (h *maxHeap) Push(x any)        { h.IntSlice = append(h.IntSlice, x.(int)) }
func (h *maxHeap) Pop() any {
	n := len(h.IntSlice)
	x := h.IntSlice[n-1]
	h.IntSlice = h.IntSlice[:n-1]
	return x
}

func people() []person {
	return []person{{"dan", 30}, {"amy", 25}, {"bob", 30}, {"cat", 25}, {"eve", 41}}
}

func try(name string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println(name, "panic:", r)
		}
	}()
	f()
}

func kind(x sort.Interface) string {
	switch x.(type) {
	case sort.IntSlice:
		return "IntSlice"
	case byAge:
		return "byAge"
	default:
		return "other"
	}
}

var global = sort.Reverse(sort.StringSlice(strings.Fields("x z y")))

func main() {
	xs := []int{3, 1, 4, 1, 5, 9, 2, 6}
	sort.Sort(sort.Reverse(sort.IntSlice(xs)))
	fmt.Println(xs, sort.IsSorted(sort.IntSlice(xs)), sort.IsSorted(sort.Reverse(sort.IntSlice(xs))))
	sort.Sort(sort.Reverse(sort.Reverse(sort.IntSlice(xs[2:6]))))
	fmt.Println(xs)
	sort.Stable(sort.IntSlice(xs))
	fmt.Println(xs)

	ss := []string{"b", "c", "a"}
	sort.Stable(sort.Reverse(sort.StringSlice(ss)))
	fs := sort.Float64Slice{2.5, -1, 7}
	sort.Sort(sort.Reverse(fs))
	fmt.Println(ss, fs)

	// a reversed value made earlier follows later writes
	r := sort.Reverse(sort.IntSlice(xs))
	xs[0] = 100
	fmt.Println(r.Len(), r.Less(0, 1), r.Less(1, 0))
	r.Swap(0, 1)
	fmt.Println(xs)
	sort.Sort(r)
	fmt.Println(xs)
	fmt.Printf("%T %v\n", r, r)
	sort.Sort(global)
	fmt.Println(global.Less(0, 1), global)

	ps := people()
	sort.Stable(byAge(ps))
	fmt.Println(ps)
	ps = people()
	sort.Stable(sort.Reverse(byAge(ps)))
	fmt.Println(ps)
	fmt.Println(sort.IsSorted(byAge(ps)), sort.IsSorted(sort.Reverse(byAge(ps))))
	sort.Sort(byName{byAge(ps), ps})
	fmt.Println(ps)
	sort.Sort(sort.Reverse(byName{byAge(ps), ps}))
	fmt.Println(ps)
	fmt.Println(sort.Reverse(byAge(ps[:2])))
	fmt.Printf("%+v\n%#v\n", sort.Reverse(byAge(ps[:1])), sort.Reverse(sort.IntSlice(xs[:2])))

	t := &table{rows: strings.Fields("q w e r t y")}
	sort.Sort(sort.Reverse(t))
	fmt.Println(t.rows, t.swaps > 0, sort.IsSorted(t))
	sort.Stable(t)
	fmt.Println(t.rows)

	is := sort.IntSlice{2, 3, 1}
	sort.Sort(sort.Reverse(&is))
	fmt.Println(is)

	var data sort.Interface = sort.IntSlice(xs)
	fmt.Println(kind(data), kind(byAge(ps)), kind(sort.Reverse(data)), data.Len())
	_, isIface := any(t).(sort.Interface)
	_, notIface := any(*t).(sort.Interface)
	fmt.Println(isIface, notIface, data != nil)

	h := &maxHeap{sort.IntSlice{5, 2, 8}}
	heap.Init(h)
	heap.Push(h, 7)
	for h.Len() > 0 {
		fmt.Print(heap.Pop(h), " ")
	}
	fmt.Println()

	words := []string{"ant", "bee", "cow", "dog"}
	for _, w := range []string{"bee", "cat", "zoo"} {
		i, ok := sort.Find(len(words), func(i int) int { return strings.Compare(w, words[i]) })
		fmt.Println(w, i, ok)
	}

	var none []int
	sort.Sort(sort.Reverse(sort.IntSlice(none)))
	sort.Stable(byAge(nil))
	fmt.Println(none == nil, sort.IsSorted(sort.IntSlice(nil)), sort.Reverse(byAge(nil)).Len())

	try("range", func() { sort.Reverse(sort.IntSlice(xs)).Less(0, 99) })
	try("script range", func() { sort.Reverse(byAge(ps)).Less(0, 99) })
	try("nil", func() { sort.Sort(nil) })
	try("reverse nil", func() { sort.Stable(sort.Reverse(nil)) })
	try("nil var", func() {
		var d sort.Interface
		sort.IsSorted(d)
	})

	done := make(chan bool)
	go func() { sort.Sort(r); sort.Sort(sort.Reverse(byAge(ps))); done <- r.Less(0, 1) }()
	fmt.Println(<-done, xs, ps)
}
