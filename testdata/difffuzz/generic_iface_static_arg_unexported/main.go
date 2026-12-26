// A result may have an interface type that the caller cannot spell: an
// unexported one, or an anonymous one with an unexported method.
package main

import (
	"fmt"
	"github.com/podhmo/minigo/testdata/difffuzz/generic_iface_static_arg_unexported/p"
)

func Name[T any](v T) string { return fmt.Sprintf("%T", new(T)) }

var g = p.New()

func main() {
	fmt.Println(Name(p.New()))
	x := p.New()
	fmt.Println(x.M(), Name(x))
	a, err := p.Two()
	fmt.Println(a.M(), Name(a), err)
	v := p.V
	fmt.Println(v.M(), Name(p.V), Name(v), g.M())
	y := p.Anon()
	fmt.Println(y)
	w := p.W
	fmt.Println(w, Name(p.Anon()) != "")
}
