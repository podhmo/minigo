package main

import (
	"errors"
	"fmt"
	"reflect"
)

type E error
type E2 E
type My struct{}

func (My) Error() string { return "" }

type S fmt.Stringer
type A any

func main() {
	e := reflect.TypeOf((*E)(nil)).Elem()
	e2 := reflect.TypeOf((*E2)(nil)).Elem()
	s := reflect.TypeOf((*S)(nil)).Elem()
	a := reflect.TypeOf((*A)(nil)).Elem()
	for _, v := range []any{1, My{}, errors.New("x"), "s", reflect.ValueOf(1), struct{}{}} {
		t := reflect.TypeOf(v)
		for _, i := range []reflect.Type{e, e2, s, a} {
			fmt.Print(t.ConvertibleTo(i), t.Implements(i), t.AssignableTo(i), " ")
		}
		fmt.Println(t)
	}
	fmt.Println(e.NumMethod(), e2.NumMethod(), s.NumMethod(), a.NumMethod())
	fmt.Println(e.Implements(e2), e2.Implements(e), s.Implements(e), a.Implements(e))
}

type R interface{ E }
type S2 S

func init() {
	s := reflect.TypeOf((*S)(nil)).Elem()
	s2 := reflect.TypeOf((*S2)(nil)).Elem()
	r := reflect.TypeOf((*R)(nil)).Elem()
	st := reflect.TypeOf((*fmt.Stringer)(nil)).Elem()
	er := reflect.TypeOf((*error)(nil)).Elem()
	for _, a := range []reflect.Type{s, s2, r, st, er, reflect.TypeOf(1), reflect.TypeOf(My{})} {
		for _, b := range []reflect.Type{s, s2, r, st, er} {
			fmt.Print(a.Implements(b), " ")
		}
		fmt.Println()
	}
}
