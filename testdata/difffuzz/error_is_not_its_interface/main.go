// error and interface{ Error() string } are different types with the same
// methods.
package main

import (
	"errors"
	"fmt"
)

type E = interface{ Error() string }

func name[T any]() string { return fmt.Sprintf("%T", (*T)(nil)) }

func main() {
	fmt.Println(name[E]())
	fmt.Println(name[error]())
	fmt.Println(name[struct{ X error }](), name[struct{ X E }]())
	var m = map[any]int{(*error)(nil): 1, (*E)(nil): 2}
	fmt.Println(len(m))
	pointers()
}

type I interface{ Error() string }
type J = interface{ Error() string }

func pointers() {
	var a interface{ Error() string } = errors.New("x")
	var b I = a
	_, ok := any(&a).(*interface{ Error() string })
	fmt.Println(ok, is[interface{ Error() string }](&a), is[J](&a), is[I](&a), is[I](&b), is[J](&b), is[error](&a))
}
func is[T any](v any) bool { _, ok := v.(*T); return ok }
