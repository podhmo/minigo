package main

import (
	"fmt"
	"iter"
	"slices"
)

type User struct{ Name string }

func small[T any, K comparable, S ~[]T](c S, f func(T) K, ex []K) S {
	var r S
	for _, v := range c {
		if !slices.Contains(ex, f(v)) {
			r = append(r, v)
		}
	}
	return r
}
func Without[T any, K comparable, S ~[]T](c S, f func(T) K, ex ...K) S { return small(c, f, ex) }
func HasKey[K comparable, V any](m map[K]V, k K) bool                  { _, ok := m[k]; return ok }
func Keyify[T comparable, S ~[]T](c S) map[T]struct{} {
	m := map[T]struct{}{}
	for _, v := range c {
		m[v] = struct{}{}
	}
	return m
}
func Partial[T1, T2, R any](f func(a T1, b T2) R, a T1) func(T2) R {
	return func(b T2) R { return f(a, b) }
}
func DropWhile[T comparable](c []T, p func(T) bool) []T {
	for len(c) > 0 && p(c[0]) {
		c = c[1:]
	}
	return c
}
func Trim[T comparable](c []T, cut ...T) []T {
	p := Partial(HasKey, Keyify(cut))
	return DropWhile(c, p)
}
func Map[T, R any](c iter.Seq[T], f func(T) R) iter.Seq[R] {
	return func(y func(R) bool) {
		for v := range c {
			if !y(f(v)) {
				return
			}
		}
	}
}
func ToPtr[T any](x T) *T { return &x }
func FromPtr[T any](x *T) T {
	if x == nil {
		var z T
		return z
	}
	return *x
}
func ToSeqPtr[T any](c iter.Seq[T]) iter.Seq[*T]   { return Map(c, ToPtr) }
func FromSeqPtr[T any](c iter.Seq[*T]) iter.Seq[T] { return Map(c, FromPtr) }
func Concat[T any, S ~[]T](cs ...S) S {
	var r S
	for _, c := range cs {
		r = append(r, c...)
	}
	return r
}

type my []string

func t1() {
	defer rec()
	fmt.Println(Without([]User{{"a"}, {"b"}}, func(u User) string { return u.Name }, "a"), len(Without([]User{}, func(u User) string { return u.Name })))
}
func t2() { defer rec(); fmt.Println(Trim([]int{1, 1, 2, 3}, 1)) }
func t3() {
	defer rec()
	for p := range ToSeqPtr(slices.Values([]int{4})) {
		fmt.Println(*p)
	}
}
func t4() {
	defer rec()
	x := 5
	for v := range FromSeqPtr(slices.Values([]*int{&x, nil})) {
		fmt.Println(v)
	}
}
func t5() {
	defer rec()
	a := my{"x"}
	fmt.Printf("%T %v\n", Concat(a, my{"y"}), Concat(a, a))
	s := []my{{"p"}, {"q"}}
	fmt.Println(Concat(s...))
}
func rec() {
	if e := recover(); e != nil {
		fmt.Println(e)
	}
}
func main() { t1(); t2(); t3(); t4(); t5() }
