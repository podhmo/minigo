// errors.As matches the declared type of its target wherever the target
// lives (a variable, a field, an element, behind a pointer) and stores
// the cause there.
package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
)

type E struct{ N int }

func (e E) Error() string { return fmt.Sprint("E", e.N) }

type P struct{ S string }

func (p *P) Error() string { return "P" + p.S }

type Code int

func (c Code) Error() string { return fmt.Sprint("code ", int(c)) }

type Coder interface {
	error
	Code() int
}

type C struct{ n int }

func (c C) Error() string { return "C" }
func (c C) Code() int     { return c.n }

type Via struct{}

func (Via) Error() string { return "via" }
func (Via) As(target any) bool {
	switch t := target.(type) {
	case *E:
		*t = E{77}
	case **P:
		*t = &P{"77"}
	default:
		return false
	}
	return true
}

type inner struct {
	E  E
	P  *P
	C  Code
	I  Coder
	Er error
	PE *fs.PathError
	NE *strconv.NumError
	A  any
}

type outer struct {
	inner
	In inner
	L  []E
	Ar [2]*P
	Q  *inner
}

func fields() {
	joined := errors.Join(errors.New("x"), fmt.Errorf("w: %w", E{1}), &P{"p"}, Code(4), C{5})
	var u outer
	fmt.Println(errors.As(joined, &u.E), u.E.N)
	fmt.Println(errors.As(joined, &u.In.P), u.In.P.S)
	fmt.Println(errors.As(joined, &u.C), int(u.C))
	fmt.Println(errors.As(joined, &u.I), u.I.Code())
	fmt.Println(errors.As(joined, &u.In.Er), u.In.Er == joined)
	fmt.Println(errors.As(E{9}, &u.In.Er), u.In.Er)
	u.L = make([]E, 2)
	fmt.Println(errors.As(joined, &u.L[1]), u.L)
	fmt.Println(errors.As(joined, &u.Ar[0]), u.Ar[0].S, u.Ar[1] == nil)
	u.Q = &inner{}
	fmt.Println(errors.As(joined, &u.Q.E), u.Q.E, errors.As(joined, &u.Q.P), u.Q.P)
	p := &u.Q.C
	fmt.Println(errors.As(joined, p), int(*p))
	fmt.Println(errors.As(joined, &*p))
}

func misses() {
	u := outer{L: []E{{3}}}
	u.E = E{8}
	err := errors.Join(errors.New("x"), Code(1))
	fmt.Println(errors.As(err, &u.E), u.E, errors.As(err, &u.L[0]), u.L)
	fmt.Println(errors.As(err, &u.P), u.P == nil, errors.As(err, &u.I), u.I == nil)
	fmt.Println(errors.As(err, &u.PE), u.PE == nil, errors.As(err, &u.Ar[1]), u.Ar[1] == nil)
	fmt.Println(errors.As(nil, &u.E), errors.As(nil, &u.Er))
}

func host() {
	_, err := os.Open("/no/such/file")
	_, nerr := strconv.Atoi("zz")
	var u outer
	fmt.Println(errors.As(err, &u.PE), u.PE.Path, errors.As(nerr, &u.PE), u.PE.Op)
	fmt.Println(errors.As(errors.Join(err, nerr), &u.In.NE), u.In.NE.Num)
	es := []*fs.PathError{nil}
	fmt.Println(errors.As(nerr, &es[0]), es[0] == nil)
	fmt.Println(errors.As(err, &es[0]), es[0].Op)
}

func method() {
	var u outer
	fmt.Println(errors.As(Via{}, &u.E), u.E, errors.As(Via{}, &u.In.P), u.In.P)
	fmt.Println(errors.As(Via{}, &u.C), int(u.C))
	l := []E{{}}
	fmt.Println(errors.As(fmt.Errorf("w %w", Via{}), &l[0]), l)
}

type Alias = E
type MyErr error
type Gen[T any] struct{ V T }

func (g Gen[T]) Error() string { return fmt.Sprint("gen ", g.V) }

type Box[T any] struct {
	Got T
	All []T
}

func find[T error](err error) (T, bool) {
	var b Box[T]
	ok := errors.As(err, &b.Got)
	return b.Got, ok
}

func inferred() {
	joined := errors.Join(errors.New("x"), E{1}, &P{"p"}, Gen[int]{3})
	p := &P{"old"}
	fmt.Println(errors.As(E{1}, &p), p.S, errors.As(joined, &p), p.S)
	e := E{5}
	fmt.Println(errors.As(&P{}, &e), e, errors.As(joined, &e), e)
	pe := &fs.PathError{Op: "old"}
	_, nerr := strconv.Atoi("zz")
	fmt.Println(errors.As(nerr, &pe), pe.Op)
	var err error = E{1}
	other := err
	fmt.Println(errors.As(&P{"q"}, &other), other)
	_, werr := strconv.Atoi("yy")
	fmt.Println(errors.As(E{4}, &werr), werr)
	q := new(E)
	fmt.Println(errors.As(joined, q), *q)
}

func named() {
	joined := errors.Join(errors.New("x"), E{1}, &P{"p"}, Gen[int]{3}, Gen[string]{"s"})
	var u struct {
		A  Alias
		M  MyErr
		G  Gen[string]
		An interface{ Code() int }
		X  any
	}
	fmt.Println(errors.As(joined, &u.A), u.A, errors.As(E{2}, &u.M), u.M)
	fmt.Println(errors.As(joined, &u.G), u.G.V, errors.As(joined, &u.An), u.An)
	fmt.Println(errors.As(E{3}, &u.X), u.X)
	g, ok := find[Gen[int]](joined)
	fmt.Println(g.V, ok)
	pp, ok := find[*P](joined)
	fmt.Println(pp.S, ok)
	type local struct{ F *P }
	var l local
	fmt.Println(errors.As(joined, &l.F), l.F.S)
}

type Arr struct{ A [2]int }

func (a Arr) Error() string { return fmt.Sprint("arr ", a.A) }

func arrays() {
	var u struct{ E Arr }
	p := &u.E.A[0]
	s := u.E.A[:]
	fmt.Println(errors.As(fmt.Errorf("w %w", Arr{[2]int{1, 2}}), &u.E), *p, s)
	var a Arr
	q := &a.A[1]
	fmt.Println(errors.As(Arr{[2]int{3, 4}}, &a), *q)
	src := Arr{[2]int{5, 6}}
	err := error(src)
	errors.As(err, &a)
	a.A[0] = 9
	fmt.Println(err, a)
}

func main() {
	fields()
	misses()
	host()
	method()
	inferred()
	named()
	arrays()
}
