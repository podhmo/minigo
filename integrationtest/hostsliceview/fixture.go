// Package hostsliceview declares slice types an embedder binds, whose
// methods run on a script slice converted to them.
package hostsliceview

import "fmt"

// Levels is a slice with value and pointer methods.
type Levels []int

// String makes a Levels print differently from a []int.
func (l Levels) String() string { return fmt.Sprintf("Levels%v", []int(l)) }

// Sum only reads the elements.
func (l Levels) Sum() (n int) {
	for _, x := range l {
		n += x
	}
	return n
}

// Scale writes every element.
func (l Levels) Scale(k int) {
	for i := range l {
		l[i] *= k
	}
}

// Each hands every index to fn, which may write the slice.
func (l Levels) Each(fn func(i int)) {
	for i := range l {
		fn(i)
	}
}

// Fail writes an element and panics.
func (l Levels) Fail() {
	l[0] = -1
	panic("fail")
}

// Push appends through the pointer receiver.
func (l *Levels) Push(xs ...int) { *l = append(*l, xs...) }

// Pop removes the last element through the pointer receiver.
func (l *Levels) Pop() int {
	last := len(*l) - 1
	x := (*l)[last]
	*l = (*l)[:last]
	return x
}

// Summer is what Total accepts.
type Summer interface{ Sum() int }

// Total takes a Levels as an interface.
func Total(s Summer) int { return s.Sum() }

// Zero takes a Levels as itself.
func Zero(l Levels) { clear(l) }

// Kind reports the dynamic type an any parameter receives.
func Kind(x any) string { return fmt.Sprintf("%T %v", x, x) }

// Make returns a Levels the host owns.
func Make() Levels { return Levels{1, 2} }

// Names is a slice whose elements are a named basic type.
type Names []Name

// Name is a string with a method.
type Name string

// Mark marks the first element.
func (n Names) Mark() { n[0] += "!" }
