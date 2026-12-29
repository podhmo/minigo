package main

import "fmt"

// An assertion to an alias of an interface, or to a type declared over one,
// keeps a nil pointer a value of the interface that is not nil.

type Msg0 interface{ M() }
type Msg = Msg0
type B struct{ a int }

func (*B) M() {}

func f(x any) string {
	switch v := x.(type) {
	case nil:
		return "nil"
	case *int:
		return "int"
	case Msg:
		if v == nil {
			return "v == nil"
		}
		return "msg"
	}
	return "?"
}

func g(x any) string {
	switch v := x.(type) {
	case *B:
		if v == nil {
			return "nil B"
		}
	case Msg:
		return "msg"
	}
	return "?"
}

func h(x Msg) string {
	if m, ok := x.(interface{ M() }); ok {
		return fmt.Sprint(m == nil, x == nil)
	}
	switch v := x.(type) {
	case fmt.Stringer, Msg:
		return fmt.Sprint(v == nil)
	default:
		return "d"
	}
}

type E Msg0

func main() {
	if e, ok := any((*B)(nil)).(E); ok {
		fmt.Println(e == nil)
	}

	fmt.Println(f((*B)(nil)), f(&B{}), g((*B)(nil)), h((*B)(nil)))
	var b *B
	fmt.Println(f(b), g(b), h(b))
}
