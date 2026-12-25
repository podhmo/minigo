// Package main converts and assigns script slices to slice types an
// embedder binds. It also runs natively, which is where the wants of
// TestHostSliceView come from.
package main

import (
	"fmt"

	"github.com/podhmo/minigo/integrationtest/hostsliceview"
)

type board struct{ hostsliceview.Levels }

func Methods() string {
	xs := []int{1, 2, 3}
	l := hostsliceview.Levels(xs)
	l.Scale(2)
	out := fmt.Sprintln(xs, l, l.Sum())
	xs[0] = 10
	l.Each(func(i int) { xs[i]++ })
	out += fmt.Sprintln(xs, hostsliceview.Total(l), hostsliceview.Kind(l))
	hostsliceview.Zero(xs[:1])
	func() {
		defer func() { out += fmt.Sprintln(recover(), xs) }()
		hostsliceview.Levels(xs[1:]).Fail()
	}()
	return out
}

func Pointer() string {
	xs := make([]int, 2, 3)
	var l hostsliceview.Levels = xs
	l.Push(5)
	l[0] = 1
	out := fmt.Sprintln(l, xs, xs[:3])
	l.Push(6)
	l[0] = 2
	out += fmt.Sprintln(l, xs, l.Pop(), len(l))
	b := board{xs}
	b.Scale(3)
	b.Push(7)
	b.Levels[1] = 8
	out += fmt.Sprintln(b.Sum(), xs, xs[:3])
	return out
}

func Assign() string {
	l := hostsliceview.Make()
	var plain []int = l
	plain[0] = 9
	names := []hostsliceview.Name{"a", "b"}
	hostsliceview.Names(names).Mark()
	var s fmt.Stringer = hostsliceview.Levels(plain)
	return fmt.Sprintln(l, plain[0], names, s) + fmt.Sprintf("%T %v %d %#v", s, s, s, s)
}

func main() {
	fmt.Printf("%q\n%q\n%q\n", Methods(), Pointer(), Assign())
}
