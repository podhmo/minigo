// Containers, iterators and tuple assignments keep the arrays they were
// given across later stores.
package main

import (
	"container/list"
	"context"
	"fmt"
	"iter"
	"slices"
	"sync"
	"sync/atomic"
)

type T struct{ A [1]int }
type E struct{ T }

func (e E) Error() string { return fmt.Sprint(e.A) }

func seq(s *T) iter.Seq[T] {
	return func(yield func(T) bool) {
		if !yield(*s) {
			return
		}
		*s = T{[1]int{8}}
		yield(*s)
	}
}

func named() (r T, err error) {
	defer func() { r.A[0]++ }()
	s := T{[1]int{1}}
	defer func() { s = T{[1]int{5}} }()
	return s, nil
}

func main() {
	s := T{[1]int{1}}
	var m sync.Map
	m.Store("k", s)
	var av atomic.Value
	av.Store(s)
	ctx := context.WithValue(context.Background(), "k", s)
	l := list.New()
	l.PushBack(s)
	p := sync.Pool{}
	p.Put(s)
	err := error(E{s})
	w := fmt.Errorf("w: %w", E{s})
	var ap atomic.Pointer[T]
	ap.Store(&s)
	s = T{[1]int{2}}
	v, _ := m.Load("k")
	fmt.Println(v, av.Load(), ctx.Value("k"), l.Front().Value, err, w, *ap.Load())
	var got []T
	for x := range seq(&s) {
		got = append(got, x)
	}
	fmt.Println(got, slices.Collect(seq(&s)))
	fmt.Println(named())
	old, s2 := s, T{}
	s, s2 = s2, s
	fmt.Println(old, s, s2)
	b := [4]byte{1, 2, 3, 4}
	bv := b[1:]
	b = [4]byte{9, 8, 7, 6}
	bb := [2][4]byte{b}
	bp := &bb[0][1]
	bb[0] = [4]byte{5, 5, 5, 5}
	fmt.Println(bv, *bp, bb)
	arr := []T{{[1]int{1}}, {[1]int{2}}}
	first := arr[0]
	arr[0], arr[1] = arr[1], arr[0]
	arr[0] = T{}
	fmt.Println(first, arr)
	slices.SortFunc(arr, func(a, b T) int { return b.A[0] - a.A[0] })
	arr[0] = T{[1]int{9}}
	fmt.Println(arr, min(b[0], b[1]))
	mx := slices.MaxFunc(arr, func(a, b T) int { return a.A[0] - b.A[0] })
	arr[0] = T{}
	fmt.Println(mx, arr)
}
