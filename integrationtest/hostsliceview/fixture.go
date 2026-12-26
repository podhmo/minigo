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

// Item is a struct element that does not compare.
type Item struct {
	Name string
	N    int
	Tags []string
}

// Items is a slice of structs.
type Items []Item

// Len, Less and Swap sort by N.
func (s Items) Len() int           { return len(s) }
func (s Items) Less(i, j int) bool { return s[i].N < s[j].N }
func (s Items) Swap(i, j int)      { s[i], s[j] = s[j], s[i] }

// Rename writes one field of every element.
func (s Items) Rename(suffix string) {
	for i := range s {
		s[i].Name += suffix
	}
}

// Add appends through the pointer receiver.
func (s *Items) Add(it Item) { *s = append(*s, it) }

// Ptrs is a slice of pointers.
type Ptrs []*Item

// Len, Less and Swap sort by N.
func (s Ptrs) Len() int           { return len(s) }
func (s Ptrs) Less(i, j int) bool { return s[i].N < s[j].N }
func (s Ptrs) Swap(i, j int)      { s[i], s[j] = s[j], s[i] }

// Replace puts a new Item in the first slot and clears the last.
func (s Ptrs) Replace() { s[0], s[len(s)-1] = &Item{Name: "new"}, nil }

// Stringers is a slice of interfaces.
type Stringers []fmt.Stringer

// Reverse moves every element.
func (s Stringers) Reverse() {
	for i, j := 0, len(s)-1; i < j; i, j = i+1, j-1 {
		s[i], s[j] = s[j], s[i]
	}
}

// Fill replaces the first element.
func (s Stringers) Fill() { s[0] = Levels{7} }

// Push appends through the pointer receiver.
func (s *Stringers) Push(x fmt.Stringer) { *s = append(*s, x) }

// Join reads the elements.
func (s Stringers) Join() (out string) {
	for _, x := range s {
		out += x.String() + ";"
	}
	return out
}

// Anys is a slice of any.
type Anys []any

// Swap swaps two elements.
func (s Anys) Swap(i, j int) { s[i], s[j] = s[j], s[i] }

// Owned returns an Items the host keeps and a func that reads it.
func Owned() (Items, func() string) {
	s := Items{{Name: "a"}}
	return s, func() string { return s[0].Name }
}

// Count takes an Items as itself.
func Count(s Items) int { return len(s) }

// Rows is a slice of slices.
type Rows [][]string

// Set writes one cell.
func (r Rows) Set(i, j int, s string) { r[i][j] = s }

// Swap swaps two rows.
func (r Rows) Swap(i, j int) { r[i], r[j] = r[j], r[i] }

// Grow appends a cell to a row.
func (r Rows) Grow(i int, s string) { r[i] = append(r[i], s) }

// Clear drops a row.
func (r Rows) Clear(i int) { r[i] = nil }

// Next removes the first row through the pointer receiver.
func (r *Rows) Next() []string {
	first := (*r)[0]
	*r = (*r)[1:]
	return first
}

// Alias makes row i share the tail of row j.
func (r Rows) Alias(i, j int) { r[i] = r[j][1:] }

// Tables is a slice of maps.
type Tables []map[string]int

// Bump adds, changes and deletes entries of the first map.
func (t Tables) Bump() {
	t[0]["a"]++
	t[0]["new"] = 5
	delete(t[0], "gone")
}

// Same makes the last map the first one.
func (t Tables) Same() { t[len(t)-1] = t[0] }

// Groups nests both.
type Groups []map[string][]int

// Scale writes the elements of every slice.
func (g Groups) Scale(k int) {
	for _, m := range g {
		for _, xs := range m {
			for i := range xs {
				xs[i] *= k
			}
		}
	}
}

// Tree is a slice of itself.
type Tree []Tree

// Size counts the nodes.
func (t Tree) Size() int {
	n := 1
	for _, c := range t {
		n += c.Size()
	}
	return n
}

// Seen bumps the first map and reports what the second one holds.
func (t Tables) Seen() int {
	t[0]["a"]++
	return t[1]["a"]
}

// Split replaces the first two rows by the halves of one new array.
func (r Rows) Split() {
	buf := []string{"p", "q", "r"}
	r[0], r[1] = buf[:2], buf[1:]
}
