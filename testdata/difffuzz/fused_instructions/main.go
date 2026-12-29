// Sequences that the compiler fuses into one instruction, at their edges:
// results that are kept or tested, values that change while an operand is
// evaluated, and panics in the middle.
package main

import "fmt"

type level int8

type grid struct {
	cells [3]int
	name  string
}

type num interface{ ~int | ~int8 | ~float64 }

func sum[T num](xs []T, by T) T {
	var s T
	for i := 0; i < len(xs); i++ {
		x := xs[i]
		s += x * by
	}
	return s
}

func id[T any](x T) T { return x }

func pick[K comparable, V any](m map[K]V, k K) V {
	f := id[V]
	v := m[k]
	return f(v)
}

func try(name string, f func()) {
	defer func() { fmt.Println(name, recover()) }()
	f()
}

func logic(a, b, c int) string {
	and := a < b && b < c
	or := a > b || b > c
	mixed := a < b && b < c || a == c
	mixed2 := (a < b || b < c) && a != c
	not := !(a < b && b != c)
	out := fmt.Sprint(and, or, mixed, mixed2, not)
	if a < b && b < c || a == c && b > 0 {
		out += " if"
	}
	if (a < b || b == 2) && (c > 1 || a > 1) {
		out += " if2"
	}
	for a < b && b < c {
		a++
		c--
	}
	return out + fmt.Sprint(" ", a, b, c)
}

func each(n int) func(func(int) bool) {
	return func(yield func(int) bool) {
		for i := 0; i < n; i++ {
			if !yield(i) {
				return
			}
		}
	}
}

func find(n, want int) (at int) {
	at = -1
	for i := range each(n) {
		if i%2 == 0 && i != want {
			continue
		}
		if i == want {
			return i
		}
		at -= i
	}
	return
}

func main() {
	for a := range 3 {
		for b := range 3 {
			fmt.Println(a, b, logic(a, b, 2))
		}
	}

	// small integer types wrap, and constants convert to them
	var b byte = 250
	for i := 0; i < 10; i++ {
		b++
	}
	b += 254
	var l level = 127
	l += 1
	l2 := l - 1
	fmt.Println(b, l, l2, l < 0, l2 >= 100, b == 2, l == l2)
	var u uint64 = 1 << 63
	u += 5
	big := u > 1<<62
	u32 := uint32(1)
	u32 -= 2
	u32 >>= 4
	fmt.Println(u, big, u32, u32 > 100)
	fmt.Printf("%T %T %T %T\n", b, l, u32, l2)

	// the right side changes the variable
	x := 1
	bump := func(by int) int { x += by; return x }
	x = x + bump(10)
	fmt.Println(x)
	x += bump(100)
	fmt.Println(x)
	y := 5
	set := func() int { y = 50; return 1 }
	y -= set()
	fmt.Println(y)
	p := &y
	*p += 2
	y = y * 2
	fmt.Println(*p, y)

	// arrays and structs are copied, and stay where slices see them
	arr := [3]int{1, 2, 3}
	view := arr[:]
	other := [3]int{7, 8, 9}
	arr = other
	other[0] = 0
	fmt.Println(view, arr, other)
	g := grid{name: "g"}
	h := g
	h.cells[1] = 4
	g = h
	h.cells[1] = 5
	h.name += "!"
	fmt.Println(g, h, g == h)

	s := "héllo"
	n := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' {
			n++
		}
	}
	s += "!"
	fmt.Println(n, s, s[0], s > "h", s == "x")
	f := 1.5
	f = f*2 + 1
	f /= 3
	var i8 any = 3
	fmt.Println(f, f > 1, i8 == 3, i8 != nil)

	m := map[string]int{"a": 1}
	k := "a"
	m[k] += 4
	v, ok := m[k]
	fmt.Println(m[k], v, ok, pick(m, k), sum([]level{100, 27, 1}, 1), sum([]float64{1, 2}, .5))
	fmt.Println(find(9, 5), find(9, 20))

	zero, i, xs := 0, 3, []int{1, 2, 3}
	try("div", func() { q := i; q = q / zero; fmt.Println(q) })
	try("rem", func() { q := b; q %= byte(zero); fmt.Println(q) })
	try("index", func() { j := i; ys := xs; e := ys[j]; fmt.Println(e) })
	try("field", func() { var g *grid; e := g.name; fmt.Println(e) })
	try("shift", func() { q, by := 1, -1; q = q << by; fmt.Println(q) })
	try("nil map", func() { var m map[string]int; k := "z"; w := m[k]; m[k] = w + 1 })
	z := 1
	try("kept", func() { z = 2; z = z / zero })
	fmt.Println(z)

	i = 0
again:
	i++
	if i < 4 && i != 3 {
		goto again
	}
	fmt.Println(i)
}
