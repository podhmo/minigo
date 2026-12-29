package main

import (
	"fmt"

	"github.com/podhmo/minigo/testdata/difffuzz/shadowed_any_result/lib"
)

func any(xs ...interface{}) bool { return len(xs) > 0 }

type string2 = string

func int32(x int) int { return x }

func main() {
	v, err := lib.F(1)
	fmt.Println(v, err)
	w := lib.G(2)
	fmt.Println(w)
	x := lib.S{X: 1}.X
	fmt.Println(x)
	y := lib.V
	v = nil
	fmt.Println(y, v, any(), int32(4))
	for _, z := range []interface{}{1} {
		q := z
		fmt.Println(q)
	}
}
