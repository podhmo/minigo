// A local struct that embeds a pointer to itself promotes no methods.
package main

import "fmt"

type M interface{ Marshal(int) error }
type E struct{ X int }

func main() {
	type A struct {
		*A
		N string
	}
	type B struct {
		*E
		N string
	}
	type C struct{ N string }
	type D struct{ C }
	type F struct{ *F }
	for _, x := range []any{&A{N: "a"}, A{}, &B{}, &C{}, &D{}, D{}, F{}} {
		_, ok := x.(M)
		fmt.Printf("%T %v\n", x, ok)
	}
}
