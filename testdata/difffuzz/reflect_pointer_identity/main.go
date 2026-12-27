// reflect.Value.Pointer tells different referents apart.
package main

import (
	"fmt"
	"reflect"
	"strings"
)

type T struct{ A, B int }

func (T) M() {}
func (T) N() {}

func top1() {}
func top2() {}

func ptr(x any) uintptr { return reflect.ValueOf(x).Pointer() }

func mk(n int) func() int { return func() int { return n } }

func main() {
	a := func(s string) string { return s }
	b := func(s string) string { return s + "x" }
	fmt.Println("func", ptr(a) == ptr(a), ptr(a) == ptr(b), ptr(top1) == ptr(top1), ptr(top1) == ptr(top2), ptr(a) != 0)
	fmt.Println("same literal", ptr(mk(1)) == ptr(mk(2)))
	fmt.Println("host func", ptr(strings.ToUpper) == ptr(strings.ToUpper), ptr(strings.ToUpper) == ptr(strings.ToLower))
	funcs := map[string]func(){"x": top1, "y": top2}
	fmt.Println("in map", ptr(funcs["x"]) == ptr(top1), ptr(funcs["y"]) == ptr(top1))

	x, y := &T{}, &T{}
	z := x
	fmt.Println("ptr", ptr(x) == ptr(z), ptr(x) == ptr(y), ptr(&x.A) == ptr(&x.A), ptr(&x.A) == ptr(&x.B), ptr(&x.B) == ptr(&y.B))
	m, n := map[int]int{}, map[int]int{}
	mm := m
	m[1] = 1
	fmt.Println("map", ptr(m) == ptr(mm), ptr(m) == ptr(n))
	s, r := []int{1, 2, 3}, []int{1, 2, 3}
	fmt.Println("slice", ptr(s) == ptr(s[:1]), ptr(s) == ptr(s[1:]), ptr(s[1:]) == ptr(&s[1]), ptr(s) == ptr(r), ptr(s[:0]) == ptr(s))
	bs := []byte("abc")
	fmt.Println("bytes", ptr(bs) == ptr(bs[:2]), ptr(bs) == ptr(bs[1:]), ptr(bs) == ptr([]byte("abc")))
	c, d := make(chan int), make(chan int)
	fmt.Println("chan", ptr(c) == ptr(c), ptr(c) == ptr(d))
	fmt.Println("nil", ptr([]int(nil)), ptr(map[int]int(nil)), ptr((*T)(nil)), ptr((func())(nil)), ptr([]int{}) != 0)

	arr := [2]T{}
	av := reflect.ValueOf(&arr).Elem()
	fmt.Println("addr", av.Index(0).UnsafeAddr() == av.Index(0).UnsafeAddr(), av.Index(0).UnsafeAddr() == av.Index(1).UnsafeAddr(), av.Index(1).UnsafeAddr() == ptr(&arr[1]))

	names := map[uintptr]string{ptr(a): "a", ptr(b): "b"}
	for _, f := range []func(string) string{b, a, b} {
		fmt.Print(names[ptr(f)], " ")
	}
	fmt.Println()
}
