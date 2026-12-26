// The sites of `*p` and `&x.f` cache how a field is reached. One site sees
// structs of several types, and the value changes between its runs.
package main

import "fmt"

type stack []int

func (s *stack) push(v int) {
	if cap(*s) > len(*s) {
		*s = (*s)[:len(*s)+1]
		s.last(v)
	} else {
		*s = append(*s, v)
	}
}

func (s *stack) last(v int) { (*s)[len(*s)-1] = v }
func (s *stack) pop()       { *s = (*s)[:len(*s)-1] }

type state struct {
	Pad  int
	Vals stack
	Pos  struct{ Line, Col int }
}

type enc struct {
	name string
	state
}

type dec struct {
	*state
	n int
}

type outer struct {
	a, b int
	dec
}

type shadow struct {
	state
	Vals stack
}

func read(p *stack) (int, stack) { return len(*p), *p }

func ref[T any](x *T, f func(*T) *stack) *stack { return f(x) }

type pair[T any] struct {
	pad int
	In  struct{ V T }
}

func (p *pair[T]) set(v T) *T {
	p.In.V = v
	return &p.In.V
}

func nilDeref(d *dec) (msg any) {
	defer func() { msg = recover() }()
	return &d.Vals
}

func main() {
	e := &enc{name: "e"}
	d := &dec{state: &state{Pad: 1}}
	o := &outer{dec: dec{state: &state{Pad: 2}}}
	s := &shadow{}
	for i := range 4 {
		for _, p := range []*stack{&e.Vals, &d.Vals, &o.Vals, &s.Vals, &s.state.Vals, ref(e, func(e *enc) *stack { return &e.Vals })} {
			p.push(i)
			n, v := read(p)
			fmt.Println(i, n, v)
		}
		if i == 2 {
			d.state = &state{Pad: 9} // the site must follow the new pointer
			o.dec = *d
		}
		e.Vals.pop()
		e.Pos.Line++
		d.Pos.Col += i
		o.Pos.Line, s.Pos.Col = i, i+1
	}
	fmt.Println(e.Vals, d.Vals, o.Vals, s.Vals, s.state.Vals)
	fmt.Println(e.Pos, d.Pos, o.Pos, s.Pos)

	pi, ps := &pair[int]{}, &pair[string]{}
	for i := range 3 {
		*pi.set(i) += 10
		*ps.set(fmt.Sprint(i)) += "!"
		fmt.Println(*pi, *ps)
	}
	fmt.Println(nilDeref(d) != nil, nilDeref(&dec{}), nilDeref(d) != nil)
}
