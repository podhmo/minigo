// errors.As and errors.AsType tell apart instantiations of one generic
// type and local types of one name, as a type assertion does.
package main

import (
	"errors"
	"fmt"
)

type Gen[T any] struct{ V T }

func (g Gen[T]) Error() string { return fmt.Sprint("gen ", g.V) }

type In struct{ N int }

type PG[T any] struct{ V T }

func (g *PG[T]) Error() string { return fmt.Sprint("pg ", g.V) }

func as[T error](err error) bool  { var t T; return errors.As(err, &t) }
func ast[T error](err error) bool { _, ok := errors.AsType[T](err); return ok }

func mk[T any](v T) error { return Gen[T]{v} }

func local1() (error, func(error) bool) {
	type L struct{ E }
	return L{}, func(err error) bool { var l L; return errors.As(err, &l) }
}

func local2() (error, func(error) bool) {
	type L struct{ E }
	return L{}, func(err error) bool { var l L; return errors.As(err, &l) }
}

type E struct{}

func (E) Error() string { return "e" }

func main() {
	e1, is1 := local1()
	e2, is2 := local2()
	fmt.Println(is1(e1), is1(e2), is2(e1), is2(e2))
	for _, e := range []error{Gen[int]{1}, Gen[string]{"s"}, mk(1), mk("s"), mk(In{1}), mk([]int{1}), mk([]string{"a"}), &PG[int]{1}, &PG[In]{}} {
		_, a := e.(Gen[int])
		_, b := e.(Gen[string])
		_, c := e.(Gen[In])
		_, d := e.(Gen[[]int])
		_, f := e.(*PG[int])
		_, h := e.(*PG[In])
		fmt.Println(a, b, c, d, f, h)
		var g1 Gen[int]
		var g2 Gen[string]
		var g3 Gen[In]
		var g4 Gen[[]int]
		var g5 *PG[int]
		var g6 *PG[In]
		fmt.Println(errors.As(e, &g1), errors.As(e, &g2), errors.As(e, &g3), errors.As(e, &g4), errors.As(e, &g5), errors.As(e, &g6))
		fmt.Println(as[Gen[int]](e), as[Gen[string]](e), as[Gen[In]](e), as[Gen[[]int]](e), as[*PG[int]](e), as[*PG[In]](e))
		fmt.Println(ast[Gen[int]](e), ast[Gen[string]](e), ast[Gen[In]](e), ast[Gen[[]int]](e), ast[*PG[int]](e), ast[*PG[In]](e))
	}
}
