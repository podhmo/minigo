// Interface type arguments compare by method set: member order, embedding
// and aliases do not make another instantiation.
package main

import (
	"errors"
	"fmt"
	"io"
)

type HasCode interface{ Code() int }
type HasName interface{ Name() string }

type (
	Lit = interface{ Code() int }
	Emb = interface{ HasCode }
	Two = interface {
		Code() int
		Name() string
	}
	TwoR = interface {
		Name() string
		Code() int
	}
	TwoE = interface {
		HasName
		HasCode
	}
	Other = interface{ Code() string }
	Int   = int
)

type Gen[T any] struct{ V T }

func (Gen[T]) Error() string { return "gen" }

type PG[T any] struct{ V T }

func (*PG[T]) Error() string { return "pg" }

type Num[T any] int
type List[T any] []T
type Dict[K comparable, V any] map[K]V
type Fn[T any] func(T) T
type Pair[A, B any] struct {
	A A
	B B
}

func is[T any](x any) bool { _, ok := x.(T); return ok }

func as[T error](err error) string {
	var t T
	a := errors.As(err, &t)
	_, b := errors.AsType[T](err)
	return fmt.Sprint(a, b)
}

func kind(x any) string {
	switch x.(type) {
	case Gen[HasCode]:
		return "Gen[HasCode]"
	case Gen[Other]:
		return "Gen[Other]"
	case Gen[Lit]:
		return "Gen[Lit]"
	case Gen[Two]:
		return "Gen[Two]"
	case *Gen[Lit]:
		return "*Gen[Lit]"
	case Gen[[]Lit]:
		return "Gen[[]Lit]"
	case Gen[Gen[Lit]]:
		return "Gen[Gen[Lit]]"
	}
	return "none"
}

type T int

// different holds types that differ only in what a name-by-name compare
// overlooks: a bound method's signature and embedding.
func different() {
	type a = interface{ io.Reader }
	type b = interface{ Read() string }
	fmt.Println(any(Num[a](1)) == any(Num[b](1)), is[Gen[a]](Gen[b]{}), is[[]a]([]b{}), is[Gen[a]](Gen[interface{ io.Reader }]{}))
	type e = struct {
		T
		X, Y int
	}
	type n = struct {
		T T
		X int
		Y int
	}
	fmt.Println(any(Num[e](1)) == any(Num[n](1)), is[Gen[e]](Gen[n]{}), is[e](n{}), is[[]e]([]n{}))
	type e1 = struct{ T }
	type n1 = struct{ T T }
	fmt.Println(any(Num[e1](1)) == any(Num[n1](1)), is[Gen[e1]](Gen[n1]{}), is[e1](n1{}), is[*e1](&n1{}), is[[]e1]([]n1{}), is[map[string]e1](map[string]n1{}))
	fmt.Println(is[Gen[e1]](Gen[struct{ T }]{}), is[Gen[n]](Gen[struct {
		T    T
		X, Y int
	}]{}))
}

func main() {
	different()
	fmt.Println(is[Gen[Lit]](Gen[Emb]{}), is[Gen[Emb]](Gen[Lit]{}), is[Gen[Lit]](Gen[Lit]{}))
	fmt.Println(is[Gen[HasCode]](Gen[Lit]{}), is[Gen[Lit]](Gen[HasCode]{}), is[Gen[Other]](Gen[Lit]{}))
	fmt.Println(is[Gen[Two]](Gen[TwoR]{}), is[Gen[TwoR]](Gen[TwoE]{}), is[Gen[Two]](Gen[Lit]{}), is[Gen[any]](Gen[Lit]{}))
	fmt.Println(is[Gen[any]](Gen[interface{}]{}), is[Gen[int]](Gen[Int]{}), is[Gen[int]](Gen[string]{}))
	fmt.Println(is[*Gen[Lit]](&Gen[Emb]{}), is[*Gen[Other]](&Gen[Emb]{}), is[*Gen[Lit]]((*Gen[Emb])(nil)))
	fmt.Println(is[Gen[[]Lit]](Gen[[]Emb]{}), is[Gen[map[string]Lit]](Gen[map[string]Emb]{}), is[Gen[func(Lit)]](Gen[func(Emb)]{}))
	fmt.Println(is[Gen[Gen[Lit]]](Gen[Gen[Emb]]{}), is[Gen[*Lit]](Gen[*Emb]{}), is[Gen[struct{ X Lit }]](Gen[struct{ X Emb }]{}))
	fmt.Println(is[Num[Lit]](Num[Emb](1)), is[Num[Other]](Num[Emb](1)))
	fmt.Println(is[List[Lit]](List[Emb]{}), is[List[Other]](List[Emb]{}), is[Dict[string, Lit]](Dict[string, Emb]{}))
	fmt.Println(is[Fn[Lit]](Fn[Emb](nil)), is[Fn[Lit]](Fn[Emb](func(e Emb) Emb { return e })))
	fmt.Println(is[Pair[Lit, Two]](Pair[Emb, TwoE]{}), is[Pair[Two, Lit]](Pair[Emb, TwoE]{}))
	fmt.Println(is[[]Lit]([]Emb{}), is[map[string]Lit](map[string]Emb{}), is[*Lit](new(Emb)), is[chan Lit](make(chan Emb)), is[[]Other]([]Emb{}))
	fmt.Println(is[[]Gen[Lit]]([]Gen[Emb]{}), is[map[string]Gen[Lit]](map[string]Gen[Emb]{}), is[[1]Gen[Lit]]([1]Gen[Emb]{}))
	fmt.Println(is[func(Lit)](func(Emb) {}), is[struct{ X Lit }](struct{ X Emb }{}))

	fmt.Println(kind(Gen[Emb]{}), kind(Gen[TwoE]{}), kind(&Gen[Emb]{}), kind(Gen[[]Emb]{}), kind(Gen[Gen[Emb]]{}), kind(Gen[HasCode]{}), kind(Gen[int]{}))
	fmt.Println(as[Gen[Lit]](Gen[Emb]{}), as[*PG[Lit]](&PG[Emb]{}), as[Gen[Other]](Gen[Emb]{}))

	fmt.Println(any(Gen[Lit]{}) == any(Gen[Emb]{}), any(Gen[Lit]{}) == any(Gen[Other]{}), any(Num[Lit](1)) == any(Num[Emb](1)))
	fmt.Println(any((*Gen[Lit])(nil)) == any((*Gen[Emb])(nil)))
	m := map[any]int{Gen[Lit]{}: 1, Num[Lit](1): 2}
	m[Gen[Emb]{}]++
	m[Num[Emb](1)]++
	fmt.Println(len(m), m[Gen[Lit]{}], m[Num[Lit](1)])

	var l Gen[Lit] = Gen[Emb]{}
	var ls List[Lit] = List[Emb]{nil}
	fmt.Println(l.V == nil, len(ls))
}
