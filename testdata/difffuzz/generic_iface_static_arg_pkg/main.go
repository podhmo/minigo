// The interface type of an argument is spelled in the package that declares
// it, which the calling file need not import.
package main

import (
	"fmt"
	"github.com/podhmo/minigo/testdata/difffuzz/generic_iface_static_arg_pkg/h"
)

func Name[T any](v T) string { return fmt.Sprintf("%T", new(T)) }

var Z = h.G
var Y = h.H

func main() {
	fmt.Println(Name(h.G), Name(h.H), Name(h.L), Name(h.N), Name(h.O), Name(Z), Name(Y), h.K)
	a := h.G
	b := h.M["a"]
	c, ok := h.M["a"]
	fmt.Println(Name(a), Name(b), Name(c), ok)
}
