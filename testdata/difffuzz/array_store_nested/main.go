// Array stores keep pointers and slices valid through named, embedded and
// anonymous types, slices of structs, and range and result variables.
package main

import "fmt"

type Row [3]int
type Grid [2]Row
type Emb struct{ Row }
type Deep struct {
	Emb
	G Grid
	X any
}

func (r *Row) Set(i, v int) { r[i] = v }
func (g *Grid) Clear()      { *g = Grid{} }

func main() {
	var g Grid
	q := &g[1][2]
	r := &g[1]
	r.Set(2, 5)
	fmt.Println(*q, g)
	g[1].Set(2, 6)
	fmt.Println(*q, *r)
	g.Clear()
	fmt.Println(*q, *r)
	*r = Row{1, 2, 3}
	fmt.Println(*q, g)

	d := Deep{}
	a, b := &d.Row[0], &d.G[1][1]
	v := d.Emb.Row[1:]
	d.Emb = Emb{Row{7, 8, 9}}
	d.G = Grid{{}, {0, 4}}
	fmt.Println(*a, *b, v)
	d.Row = Row{1, 1, 1}
	fmt.Println(*a, v)
	d = Deep{Emb: Emb{Row{3, 3, 3}}, X: Row{1}}
	fmt.Println(*a, *b, v)
	x := d.X
	d.X = Row{2}
	fmt.Println(x, d.X)

	s := []Deep{{}, {}}
	e := &s[1].G[0][0]
	w := s[1].G[0][:2]
	s[1].G[0] = Row{4, 5, 6}
	fmt.Println(*e, w)
	s[1] = Deep{G: Grid{{8, 9}}}
	fmt.Println(*e, w)
	s = append(s, Deep{})
	s[1].G[0][0] = 100
	fmt.Println(*e, w[0], s[1].G[0][0])

	var an struct {
		A [2]int
		B struct{ C [2]int }
	}
	p1, p2 := &an.A[1], &an.B.C[0]
	an = struct {
		A [2]int
		B struct{ C [2]int }
	}{A: [2]int{1, 2}, B: struct{ C [2]int }{[2]int{3, 4}}}
	fmt.Println(*p1, *p2)
	an.B = struct{ C [2]int }{[2]int{5, 6}}
	fmt.Println(*p2)

	fs := [3]func(){}
	hist := [][2]int{}
	cur := [2]int{}
	for i := range fs {
		cur[0] = i
		hist = append(hist, cur)
		fs[i] = func() { fmt.Print(cur, " ") }
		cur = [2]int{0, i}
	}
	fmt.Println(hist)
	fs[0]()
	fmt.Println()

	ps := []*[2]int{}
	for _, c := range hist {
		ps = append(ps, &c)
	}
	fmt.Println(*ps[0], *ps[2])
	for g[0] = range map[Row]int{{9, 9, 9}: 1} {
	}
	fmt.Println(g[0])
	ch := make(chan [2]int, 1)
	ch <- hist[1]
	hist[1] = [2]int{-1, -1}
	fmt.Println(<-ch, hist)
	m := map[string][2]int{"a": cur}
	cur = [2]int{50, 50}
	fmt.Println(m, m["a"] == cur)
	func() (res [2]int) {
		defer func() { fmt.Println(res) }()
		res = cur
		cur = [2]int{}
		return [2]int{res[0], 1}
	}()
	grid := [3][3]int{{1}, {2}, {3}}
	grid[0], grid[1], grid[2] = grid[2], grid[0], grid[1]
	fmt.Println(grid)
	copy(grid[:], grid[1:])
	fmt.Println(grid)
}
