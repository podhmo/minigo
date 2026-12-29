package main

import (
	"fmt"
	"iter"
	"reflect"
)

func main() {
	f := func(yield func(int) bool) { _ = yield(1) && yield(2) }
	n, stop := iter.Pull(reflect.ValueOf(f).Seq())
	v, ok := n()
	fmt.Println(v.Interface(), ok)
	v, ok = n()
	fmt.Println(v.Interface(), ok)
	_, ok = n()
	fmt.Println(ok)
	stop()
	g := func(yield func(string, error) bool) { yield("a", nil) }
	n2, stop2 := iter.Pull2(reflect.ValueOf(g).Seq2())
	a, b, ok := n2()
	fmt.Println(a, b.IsNil(), ok)
	stop2()
}
