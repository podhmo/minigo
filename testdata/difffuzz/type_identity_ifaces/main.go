package main

import (
	"fmt"
	"io"
	"reflect"
)

type HasCode interface{ Code() int }
type Int = int
type (
	Lit = interface{ Code() int }
	Emb = interface{ HasCode }
	Oth = interface{ Code() string }
	Nam = interface{ Name() }
	RE  = interface{ io.Reader }
	RD  = interface {
		Read(p []byte) (n int, err error)
	}
	RS  = interface{ Read() string }
	RC  = interface{ io.ReadCloser }
	RC2 = interface {
		io.Closer
		io.Reader
	}
	EE = interface{ error }
	ES = interface{ Error() string }
	ST = interface{ fmt.Stringer }
	SS = interface{ String() string }
)
type G[T any] struct{ V T }
type N[T any] int

func (G[T]) Error() string { return "g" }

// pair compares types built from A with the same types built from B. Each
// line has eight map keys when A and B are one type and sixteen otherwise.
func pair[A, B any](name string) {
	m := map[any]int{}
	m[G[*A]{}]++
	m[G[*B]{}]++
	m[N[A](1)]++
	m[N[B](1)]++
	m[[1]*A{}]++
	m[[1]*B{}]++
	m[(*A)(nil)]++
	m[(*B)(nil)]++
	m[G[chan A]{}]++
	m[G[chan B]{}]++
	m[struct{ X *A }{}]++
	m[struct{ X *B }{}]++
	m[(chan A)(nil)]++
	m[(chan B)(nil)]++
	m[G[G[*A]]{}]++
	m[G[G[*B]]{}]++
	_, is := any(G[A]{}).(G[B])
	_, isS := any([]A{}).([]B)
	r := func(a, b any) bool { return reflect.TypeOf(a) == reflect.TypeOf(b) }
	fmt.Println(name, len(m), is, isS, any(N[A](1)) == any(N[B](1)),
		r(G[A]{}, G[B]{}), r([]A{}, []B{}), r(map[string]A{}, map[string]B{}), r(new(A), new(B)), r(struct{ X A }{}, struct{ X B }{}), r(func(A) {}, func(B) {}), r(G[[]A]{}, G[[]B]{}),
		reflect.TypeFor[A]() == reflect.TypeFor[B](),
		reflect.DeepEqual(G[A]{}, G[B]{}), reflect.DeepEqual([]A{}, []B{}), reflect.DeepEqual(map[string]A{}, map[string]B{}), reflect.DeepEqual(N[A](1), N[B](1)), reflect.DeepEqual((*G[A])(nil), (*G[B])(nil)), reflect.DeepEqual(&G[A]{}, &G[B]{}),
		reflect.TypeOf(G[A]{}).AssignableTo(reflect.TypeOf(G[B]{})), reflect.TypeOf([]A{}).ConvertibleTo(reflect.TypeOf([]B{})))
}

func main() {
	pair[Lit, Lit]("same")
	pair[Lit, Emb]("lit emb")
	pair[Lit, Oth]("lit other")
	pair[Lit, Nam]("lit name")
	pair[Lit, HasCode]("lit named")
	pair[Lit, any]("lit any")
	pair[any, interface{}]("any")
	pair[RE, RD]("reader")
	pair[RE, RS]("reader other")
	pair[RD, RS]("reads")
	pair[RC, RC2]("readcloser")
	pair[RE, RC]("reader closer")
	pair[EE, ES]("error")
	pair[ST, SS]("stringer")
	pair[[]Int, []int]("alias")
	pair[int, string]("basic")
	pair[struct{ E Emb }, struct{ E Lit }]("struct")
	pair[func(Emb) RE, func(Lit) RD]("func")
	pair[struct{ HasCode }, struct{ HasCode HasCode }]("embedded")
}
