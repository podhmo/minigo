// Package main calls promoted pointer methods on every kind of embedded
// field, from one call site that sees more struct types than it remembers.
package main

import "fmt"

type Base struct{ n int }

func (b *Base) Add(d int) int { b.n += d; return b.n }
func (b *Base) Self() *Base   { return b }
func (b Base) Get() int       { return b.n }

type Adder interface {
	Add(int) int
	Get() int
}

type (
	Val  struct{ Base }
	Ptr  struct{ *Base }
	Deep struct {
		pad string
		Val
	}
	DeepPtr struct{ *Ptr }
	Iface   struct{ Adder }
	T1      struct{ Base }
	T2      struct {
		a, b int
		Base
	}
	T3   struct{ Deep }
	T4   struct{ *Deep }
	T5   struct{ Base }
	Over struct{ Base }
)

func (o *Over) Add(d int) int { return o.Base.Add(d * 100) }

func all() []Adder {
	return []Adder{
		&Val{}, &Ptr{&Base{1}}, &Deep{}, &DeepPtr{&Ptr{&Base{2}}}, &Iface{&Val{}},
		&T1{}, &T2{}, &T3{}, &T4{&Deep{}}, &T5{}, &Over{}, &Base{3}, Ptr{&Base{4}},
	}
}

func methodValues() {
	v := Val{Base{10}}
	add := v.Add
	v.n = 20
	fmt.Println(add(1), v.n, v.Self() == &v.Base)

	// a method value keeps the pointer it was made with
	p := Ptr{&Base{30}}
	old := p.Base
	add = p.Add
	p.Base = &Base{40}
	fmt.Println(add(1), p.n, old.n, p.Self() == p.Base)

	d := DeepPtr{&Ptr{&Base{50}}}
	add = d.Add
	d.Ptr = &Ptr{&Base{60}}
	fmt.Println(add(1), d.n)

	fmt.Println((*Val).Add(&v, 5), Ptr.Add(p, 5), v.n, p.n)
}

func deferred() (n int) {
	v := Deep{}
	defer func() { n = v.n }()
	defer v.Add(1)
	done := make(chan int)
	go func(f func(int) int) { done <- f(2) }(v.Add)
	<-done
	return 0
}

func nilEmbedded() {
	defer func() { fmt.Println("recovered:", recover()) }()
	var p Ptr
	fmt.Println(p.Self() == nil)
	fmt.Println(p.Add(1))
}

func main() {
	xs := all()
	for round := range 3 {
		for i, x := range xs {
			fmt.Print(x.Add(i+round), "/", x.Get(), " ")
		}
		fmt.Println()
	}
	methodValues()
	fmt.Println(deferred())
	nilEmbedded()
}
