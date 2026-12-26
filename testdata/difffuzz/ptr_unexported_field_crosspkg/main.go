package main

import (
	"fmt"

	"github.com/podhmo/minigo/testdata/difffuzz/ptr_unexported_field_crosspkg/field"
)

// A pointer to an unexported field is read and written by a package that
// cannot name the field.
type point struct {
	_    [0]func()
	x, z field.Element
	n    int
}

func from(p *point) *field.Element { return new(field.Element).Set(&p.z) }

func main() {
	p := &point{n: 3}
	fmt.Println(field.Load(&p.n))
	field.Store(&p.n)
	fmt.Println(p.n)
	p.x.Set(field.New(4))
	p.z.Add(&p.x, field.New(4))
	fmt.Println(*from(p))
	a := []*point{{}, {n: 1}}
	for _, q := range a {
		fmt.Println(*from(q))
	}
	var arr [3]point
	arr[1].z.Set(&p.z)
	for i := range arr {
		fmt.Println(*from(&arr[i]))
	}
	fmt.Println(*new(field.Element).Set(&arr[1].z))
	*p = arr[0]
	fmt.Println(*from(p))
	pp := &p.n
	field.Swap(pp, &a[1].n)
	fmt.Println(p.n, a[1].n)
	field.Inc(pp)
	fmt.Println(p.n)
	q := new(point)
	*q = *p
	fmt.Println(*from(q))
}
