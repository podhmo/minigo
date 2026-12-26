// Package main converts and assigns script slices to slice types an
// embedder binds. It also runs natively, which is where the wants of
// TestHostSliceView come from.
package main

import (
	"fmt"
	"sort"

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

func show(xs []hostsliceview.Item) (out []string) {
	for _, x := range xs {
		out = append(out, fmt.Sprint(x.Name, x.N, x.Tags))
	}
	return out
}

func Structs() string {
	xs := []hostsliceview.Item{{Name: "b", N: 2, Tags: []string{"t"}}, {Name: "a", N: 1}, {Name: "c", N: 3}}
	p := &xs[0]
	sort.Sort(hostsliceview.Items(xs))
	out := fmt.Sprintln(show(xs), p.N, p.Name)
	var v hostsliceview.Items = xs
	v.Rename("!")
	v[0].N = 9
	out += fmt.Sprintln(show(xs), len(v), p.Name, hostsliceview.Count(xs), hostsliceview.Count(v))
	p.N = 5
	sort.Sort(sort.Reverse(v))
	out += fmt.Sprintln(show(xs), v.Less(0, 1))
	v.Add(hostsliceview.Item{Name: "d"})
	out += fmt.Sprintln(len(v), len(xs), v[3].Name)
	xs = append(xs[:1], xs[2:]...)
	hostsliceview.Items(xs).Swap(0, 1)
	var plain []hostsliceview.Item = hostsliceview.Items(xs)
	plain[0].Name = "z"
	return out + fmt.Sprintln(show(xs))
}

func Pointers() string {
	a, b, c := &hostsliceview.Item{Name: "a", N: 3}, &hostsliceview.Item{Name: "b", N: 2}, &hostsliceview.Item{Name: "c", N: 1}
	xs := []*hostsliceview.Item{a, b, c}
	sort.Sort(hostsliceview.Ptrs(xs))
	xs[0].Name = "first"
	out := fmt.Sprintln(xs[0] == c, xs[1] == b, xs[2] == a, c.Name)
	var v hostsliceview.Ptrs = xs
	v.Swap(0, 2)
	out += fmt.Sprintln(xs[0] == a, v[2] == c, v[0].Name)
	v.Replace()
	xs[0].N = 4
	return out + fmt.Sprintln(v[0].Name, v[0].N, xs[1] == b, xs[2] == nil, len(v))
}

type word struct{ s string }

func (w *word) String() string { return w.s }

func Ifaces() string {
	a, b := &word{"a"}, &word{"b"}
	xs := []fmt.Stringer{a, b, nil}
	v := hostsliceview.Stringers(xs[:2])
	v.Reverse()
	out := fmt.Sprintln(xs[0] == b, xs[1] == a, xs[2] == nil, v.Join())
	xs[0].(*word).s = "B"
	out += fmt.Sprintln(b.s, v.Join())
	v.Fill()
	out += fmt.Sprintf("%T %v %v\n", xs[0], xs[0], xs[1] == a)
	m := map[string]int{"k": 1}
	ys := []any{1, m, a, []int{1}}
	hostsliceview.Anys(ys).Swap(0, 2)
	hostsliceview.Anys(ys).Swap(1, 3)
	return out + fmt.Sprintln(ys[0] == a, ys[1], ys[2] == 1, ys[3])
}

// Shared checks what stays shared after a method moved or changed elements.
func Shared() string {
	owned, name := hostsliceview.Owned()
	var xs []hostsliceview.Item = owned
	v := hostsliceview.Items(xs)
	v.Rename("!")
	v.Rename("?")
	out := fmt.Sprintln(name(), v[0].Name)

	inner, m := []string{"a"}, map[string]int{"k": 1}
	ys := []any{inner, m, 0}
	hostsliceview.Anys(ys).Swap(0, 2)
	hostsliceview.Anys(ys).Swap(0, 1)
	inner[0], m["k"] = "b", 2
	out += fmt.Sprintln(ys)
	loop := make([]any, 2)
	loop[0], loop[1] = loop, 1
	hostsliceview.Anys(loop).Swap(0, 1)
	out += fmt.Sprintln(loop[0], loop[1].([]any)[0], len(loop[1].([]any)))

	w := &word{"w"}
	var s hostsliceview.Stringers = []fmt.Stringer{w}
	s.Push(hostsliceview.Levels([]int{7}))
	return out + fmt.Sprintln(len(s), s[0] == w, s.Join())
}

// Printed prints structs held by value and by pointer.
func Printed() string {
	x := hostsliceview.Item{Name: "a", N: 1}
	xs := []hostsliceview.Item{x, {Tags: []string{"t"}}}
	out := fmt.Sprintln(x, &x, xs, map[string]hostsliceview.Item{"k": x})
	return out + fmt.Sprintf("%+v %v %T\n", x, struct{ X hostsliceview.Item }{x}, x)
}

// Rows checks a slice of slices.
func Rows() string {
	xs := [][]string{{"a", "b"}, {"c"}, nil, make([]string, 1, 4)}
	row, spare := xs[0], xs[3]
	var v hostsliceview.Rows = xs
	v.Set(0, 1, "B")
	v.Swap(0, 1)
	row[0] = "A"
	out := fmt.Sprintln(xs, row, xs[2] == nil)
	v.Grow(3, "x")
	v.Grow(2, "y")
	out += fmt.Sprintln(xs, len(spare), spare[:2], len(v[3]))
	v.Alias(2, 1)
	xs[2][0] = "shared"
	v.Clear(0)
	out += fmt.Sprintln(row, xs[0] == nil, v)
	first := v.Next()
	next := v.Next()
	v[0][0] = "again"
	out += fmt.Sprintln(first == nil, len(next), len(v), row, xs)

	flat := []string{"0", "1", "2", "3"}
	parts := [][]string{flat[2:], flat[:2], flat[1:3]}
	hostsliceview.Rows(parts).Set(2, 1, "two")
	hostsliceview.Rows(parts).Set(1, 1, "one")
	return out + fmt.Sprintln(flat, parts)
}

// Maps checks a slice of maps, also with slices in them, and a recursive
// type.
func Maps() string {
	m := map[string]int{"a": 1, "gone": 2, "keep": 3}
	xs := []map[string]int{m, m, nil}
	hostsliceview.Tables(xs).Bump()
	out := fmt.Sprintln(m, xs)
	var v hostsliceview.Tables = xs
	v.Same()
	xs[2]["a"] = 9
	out += fmt.Sprintln(m, len(v))

	ns := []int{1, 2}
	hostsliceview.Groups([]map[string][]int{{"n": ns}, {"m": {3}}}).Scale(3)
	t := []hostsliceview.Tree{nil, nil}
	return out + fmt.Sprintln(ns, hostsliceview.Tree(t).Size())
}

// Zero checks nil, made and literal values.
func Zero() string {
	var l hostsliceview.Levels
	out := fmt.Sprintln(l == nil, len(l), hostsliceview.Levels{1, 2}, make(hostsliceview.Levels, 2, 3))
	l = []int{1}
	l = nil
	l.Push(4)
	l = append(l, 5)
	return out + fmt.Sprintln(l, len(l))
}

// Aliases checks containers that share storage among themselves.
func Aliases() string {
	xs := [][]string{nil, nil}
	r := hostsliceview.Rows(xs)
	r.Grow(0, "x")
	row := xs[0]
	r.Set(0, 0, "y")
	out := fmt.Sprintln(xs, row)
	r.Split()
	r.Set(0, 1, "Q")
	xs[1][1] = "R"
	out += fmt.Sprintln(xs, xs[0][:3])

	a := []int{1, 2, 3}
	hostsliceview.Groups([]map[string][]int{{"n": a[1:]}, {"n": a[:2:2]}}).Scale(2)
	m := map[string]int{"a": 1}
	out += fmt.Sprintln(a, hostsliceview.Tables([]map[string]int{m, m}).Seen(), m)

	cell, table := []string{"c"}, map[string]int{"a": 1}
	lit, tables := hostsliceview.Rows{cell, 2: []string{"d"}}, hostsliceview.Tables{table, nil}
	var plain [][]string = lit
	plain[2] = []string{"new"}
	lit.Set(0, 0, "C")
	tables[0]["a"] = 2
	made := make(hostsliceview.Rows, 1, 2)
	made.Grow(0, "g")
	return out + fmt.Sprintln(cell, lit, table, tables[1] == nil, made, lit[1] == nil)
}

func main() {
	fmt.Printf("%q\n%q\n%q\n", Methods(), Pointer(), Assign())
	fmt.Printf("%q\n%q\n%q\n", Structs(), Pointers(), Ifaces())
	fmt.Printf("%q\n%q\n", Shared(), Printed())
	fmt.Printf("%q\n%q\n%q\n%q\n", Rows(), Maps(), Zero(), Aliases())
}
