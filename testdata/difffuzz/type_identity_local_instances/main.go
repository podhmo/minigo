package main

import (
	"fmt"
	"reflect"
)

// A type declared in a generic function is one type per instantiation,
// also inside a composite type.

func array[T any]() any {
	type L struct{ X T }
	return [1]*L{}
}

func argument[T any]() any {
	type A struct{ V T }
	return array[A]()
}

func slice[T any]() (any, func(any) bool) {
	type L struct{ X T }
	return []L{}, func(v any) bool { _, ok := v.([]L); return ok }
}

func mapping[T any]() (any, func(any) bool) {
	type L struct{ X T }
	return map[string]L{}, func(v any) bool {
		switch v.(type) {
		case map[string]L:
			return true
		}
		return false
	}
}

func function[T any]() (any, func(any) bool) {
	type L struct{ X T }
	return func(L) {}, func(v any) bool { _, ok := v.(func(L)); return ok }
}

func nested[T any]() any {
	type L struct{ X T }
	return struct{ F [1]*L }{}
}

func main() {
	fmt.Println(array[int]() == array[string](), array[int]() == array[int]())
	fmt.Println(argument[int]() == argument[string](), argument[int]() == argument[int]())
	fmt.Println(nested[int]() == nested[string](), nested[int]() == nested[int]())

	a, isA := slice[int]()
	b, isB := slice[string]()
	fmt.Println(isA(a), isA(b), isB(a), isB(b))
	a, isA = mapping[int]()
	b, isB = mapping[string]()
	fmt.Println(isA(a), isA(b), isB(a), isB(b))
	a, isA = function[int]()
	b, isB = function[string]()
	fmt.Println(isA(a), isA(b), isB(a), isB(b))
	fmt.Println(reflect.TypeOf(a) == reflect.TypeOf(b))

	type L int
	var f any = func(L) {}
	_, ok := f.(func(L))
	_, isInt := f.(func(int))
	fmt.Println(ok, isInt)
	fmt.Printf("%T\n", f)
}
