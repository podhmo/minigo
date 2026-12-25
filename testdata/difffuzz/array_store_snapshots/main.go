// Values taken before a store keep their arrays: deferred and spawned call
// arguments, panic values, results, interface elements and filled slots.
package main

import (
	"fmt"
	"reflect"
	"slices"
)

type A [1]int
type B [1]int
type T struct {
	A [1]int
	X any
}

func (t T) Show(tag string) { fmt.Println(tag, t.A, t.X) }
func (a A) Show(tag string) { fmt.Println(tag, a) }

func two() (T, int) { return T{A: [1]int{1}}, 2 }

func fills() {
	s := make([][1]int, 3)
	clear(s)
	s[0] = [1]int{7}
	fmt.Println(s)
	ts := make([]T, 3)
	clear(ts)
	ts[0] = T{A: [1]int{7}}
	fmt.Println(ts)
	q := &s[1][0]
	s[1] = [1]int{3}
	clear(s)
	s[1][0] = 4
	fmt.Println(*q, s)
	s = slices.Grow(s, 5)[:6]
	s[4] = [1]int{5}
	fmt.Println(s)
	s = slices.Repeat([][1]int{{1}}, 3)
	s[0] = [1]int{5}
	fmt.Println(s)
	s = slices.Insert(s, 1, s[0], s[0])
	s[0] = [1]int{6}
	fmt.Println(s)
	full := s
	s = slices.Delete(s, 0, 2)
	full[4] = [1]int{8}
	fmt.Println(s, full)
	m := reflect.MakeSlice(reflect.TypeOf(s), 2, 2).Interface().([][1]int)
	m[0] = [1]int{9}
	fmt.Println(m)
	var arr [3][1]int
	arr[0] = [1]int{1}
	lit := [4][1]int{2: {5}}
	lit[0] = [1]int{6}
	fmt.Println(arr, lit)
	ap := append([][1]int{}, arr[0], arr[0])
	ap[0] = [1]int{4}
	fmt.Println(ap, arr)
	ap = append(ap, ap...)
	ap[0] = [1]int{5}
	fmt.Println(ap)
	cp := make([][1]int, 2)
	copy(cp, ap)
	ap[1] = [1]int{77}
	cp[0] = [1]int{66}
	fmt.Println(cp, ap)
	slices.Reverse(ap)
	ap[0] = [1]int{55}
	fmt.Println(ap)
	cl := slices.Clone(ap)
	ap[1] = [1]int{44}
	fmt.Println(cl, ap)
}

func late() (out T) {
	s := T{A: [1]int{1}}
	a := A{1}
	defer fmt.Println("defer", s, a)
	defer s.Show("recv")
	defer a.Show("recv arr")
	defer func(t T, b A) { fmt.Println("fn", t, b) }(s, a)
	defer func(ts ...T) { fmt.Println("var", ts) }(s, s)
	f, g := s.Show, a.Show
	h := T.Show
	defer h(s, "expr")
	var e any = s
	es := []any{s, a}
	st := struct{ In T }{s}
	mp := map[string]T{"k": s}
	ch := make(chan T, 1)
	ch <- s
	done := make(chan bool)
	ready := make(chan bool)
	go func(t T, b A) { <-ready; fmt.Println("go", t, b); done <- true }(s, a)
	cl := func() T { return s }()
	s, a = T{A: [1]int{2}}, A{2}
	ready <- true
	<-done
	f("value")
	g("value")
	fmt.Println(e, es, st, mp, <-ch, cl)
	x, n := two()
	defer fmt.Println("tuple", x, n)
	x = T{}
	return s
}

func ret() T {
	s := T{A: [1]int{1}}
	defer func() { s = T{A: [1]int{2}} }()
	return s
}

func retA() [1]int {
	s := [1]int{1}
	defer func() { s = [1]int{2} }()
	return s
}

func retTwo() (T, [1]int) {
	s := T{A: [1]int{1}}
	defer func() { s = T{A: [1]int{2}} }()
	return s, s.A
}

func pan() {
	s := T{A: [1]int{1}}
	defer func() { fmt.Println(recover()) }()
	defer func() { s = T{A: [1]int{2}} }()
	panic(s)
}

func ifaces() {
	s := []any{A{1}, [1]int{1}, T{X: A{1}}, [1]int{3}}
	s[0] = B{2}
	_, ok := s[0].(B)
	s[1] = [1]string{"x"}
	fmt.Printf("%v %T %T\n", ok, s[0], s[1])
	t := T{X: A{1}}
	t.X = B{2}
	fmt.Printf("%T\n", t.X)
	t = T{X: [1]string{"q"}}
	fmt.Printf("%T %v\n", t.X, t)
	ts := []T{{X: A{1}}}
	ts[0] = T{X: B{3}}
	fmt.Printf("%T\n", ts[0].X)
	var x any = A{1}
	y := x
	x = B{2}
	fmt.Printf("%T %T %v\n", x, y, y)
	p := &x
	*p = A{4}
	fmt.Printf("%T\n", x)
	x = [1]any{A{1}}
	x = [1]any{B{1}}
	fmt.Printf("%T\n", x.([1]any)[0])
	arr := [1]any{A{1}}
	arr = [1]any{B{1}}
	fmt.Printf("%T\n", arr[0])
	var i interface{ Show(string) } = A{1}
	i = T{A: [1]int{3}}
	i.Show("i")
	an := []any{struct{ A [1]int }{}}
	an[0] = T{}
	fmt.Printf("%T\n", an[0])
	switch v := s[3].(type) {
	case [1]int:
		s[3] = [1]int{9}
		fmt.Println(v, s[3])
	}
	mm := map[string][1]int{"a": {1}}
	z := mm["a"]
	mm["a"] = [1]int{2}
	fmt.Println(z, mm)
}

func main() {
	fills()
	fmt.Println(late())
	fmt.Println(ret(), retA())
	fmt.Println(retTwo())
	pan()
	ifaces()
}
