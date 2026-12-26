package main

import (
	"fmt"

	"github.com/podhmo/minigo/testdata/difffuzz/ptr_promoted_field_pinned/field"
)

// A pointer to a promoted field keeps naming the field it was taken from.
type Inner struct{ n, E int }
type Mid struct{ *Inner }
type Wrap struct{ Mid }
type Val struct{ Inner }

type Local struct{ n int }
type Both struct {
	Local
	field.Foreign
}

func main() {
	old := &Inner{n: 1, E: 10}
	w := Wrap{Mid{old}}
	p, e := &w.n, &w.E
	fmt.Println(p == &old.n)
	w.Inner = &Inner{n: 2, E: 20}
	fmt.Println(field.Load(p), *p, *e, w.n, w.E)
	field.Store(p, 3)
	*e = 30
	fmt.Println(*old, *w.Inner)

	v := Val{Inner{n: 1}}
	q := &v.n
	v.Inner = Inner{n: 5}
	fmt.Println(field.Load(q))
	field.Store(q, 6)
	v2 := v
	fmt.Println(v.n, v2)

	b := Both{Local{3}, field.NewForeign(4)}
	r := &b.n
	fmt.Println(field.Load(r))
	b.Local = Local{7}
	fmt.Println(field.Load(r))
	field.Store(r, 8)
	fmt.Println(b)

	func() {
		defer func() { fmt.Println(recover() != nil) }()
		var z Wrap
		_ = &z.n
	}()
}
