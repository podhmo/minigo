package main

import (
	"fmt"
	"reflect"
)

type I[T any] = interface{ M(T) }

func shadowed[T any]() (any, any) {
	outer := any([0]T{})
	{
		type T string
		return outer, [0]T{}
	}
}

func local1() reflect.Type {
	type L int
	return reflect.TypeFor[interface {
		error
		M(L)
	}]()
}

func local2() reflect.Type {
	type L int
	return reflect.TypeFor[interface {
		error
		M(L)
	}]()
}

type E = interface{ error }
type EM = interface{ Error() string }

func main() {
	a, b := shadowed[int]()
	fmt.Println("shadowed", len(map[any]int{a: 1, b: 2}), len(map[any]int{a: 1, [0]int{}: 2}))

	m := map[any]int{}
	m[[0]*I[I[int]]{}]++
	m[[0]*I[I[string]]{}]++
	m[[0]*I[I[I[int]]]{}]++
	m[[0]*interface{ M(interface{ M(int) }) }{}]++
	fmt.Println("nested alias", len(m))

	fmt.Println("local parameter", local1() == local2(), local1() == local1())

	e := reflect.TypeFor[E]()
	fmt.Println("built",
		reflect.SliceOf(e) == reflect.TypeFor[[]EM](),
		reflect.PointerTo(e) == reflect.TypeFor[*EM](),
		reflect.ArrayOf(2, e) == reflect.TypeFor[[2]EM](),
		reflect.MapOf(e, e) == reflect.TypeFor[map[EM]EM](),
		reflect.ChanOf(reflect.RecvDir, e) == reflect.TypeFor[<-chan EM](),
		reflect.TypeOf(reflect.New(e).Interface()) == reflect.TypeFor[*EM](),
		reflect.SliceOf(e) == reflect.TypeFor[[]I[int]](),
		reflect.SliceOf(local1()) == reflect.SliceOf(local2()))
}
