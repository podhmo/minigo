package main

import "fmt"

type It[T any] struct{ C <-chan T }
type Set[T comparable] interface {
	Add(val T) bool
	Append(val ...T) int
	Clone() Set[T]
	Each(func(T) bool)
	Iter() <-chan T
	Iterator() *It[T]
	Pop() (T, bool)
	PopN(n int) ([]T, int)
	Remove(i T)
	ToSlice() []T
}
type us[T comparable] map[T]struct{}

func (s *us[T]) Add(v T) bool                      { (*s)[v] = struct{}{}; return true }
func (s *us[T]) Append(v ...T) int                 { return 0 }
func (s *us[T]) Clone() Set[T]                     { return s }
func (s *us[T]) Each(func(T) bool)                 {}
func (s *us[T]) Iter() <-chan T                    { return nil }
func (s *us[T]) Iterator() *It[T]                  { return nil }
func (s us[T]) Pop() (v T, ok bool)                { return }
func (s *us[T]) PopN(n int) (items []T, count int) { return nil, 0 }
func (s us[T]) Remove(v T)                         {}
func (s us[T]) ToSlice() []T {
	var r []T
	for k := range s {
		r = append(r, k)
	}
	return r
}

type ts[T comparable] struct {
	n   int
	uss *us[T]
}

func (s *ts[T]) Add(v T) bool          { return s.uss.Add(v) }
func (s *ts[T]) Append(v ...T) int     { return 0 }
func (s *ts[T]) Clone() Set[T]         { return s }
func (s *ts[T]) Each(func(T) bool)     {}
func (s *ts[T]) Iter() <-chan T        { return nil }
func (s *ts[T]) Iterator() *It[T]      { return nil }
func (s *ts[T]) Pop() (T, bool)        { return s.uss.Pop() }
func (s *ts[T]) PopN(n int) ([]T, int) { return nil, 0 }
func (s *ts[T]) Remove(v T)            {}
func (s *ts[T]) ToSlice() []T          { return s.uss.ToSlice() }

func NewU[T comparable](v ...T) Set[T] {
	s := &us[T]{}
	for _, x := range v {
		s.Add(x)
	}
	return s
}
func NewT[T comparable](v ...T) Set[T] {
	s := &ts[T]{uss: &us[T]{}}
	for _, x := range v {
		s.Add(x)
	}
	return s
}
func eq[T comparable](a, b Set[T]) { var z T; fmt.Printf("%T %v\n", z, a.ToSlice()) }

func main() {
	eq(NewU(1), NewU(1))
	eq(NewU([]int{}...), NewU[int]())
	eq(NewT(1), NewT(1))
	eq(NewT([]int{}...), NewT[int]())
	eq(NewT[string](), NewU[string]())
}
