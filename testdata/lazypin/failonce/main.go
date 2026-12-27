// Package failonce records each attempt to initialize it, then panics.
package failonce

import "github.com/podhmo/minigo/testdata/lazypin/counter"

func init() {
	counter.Hit()
	panic("BOOM: failonce initialized")
}

type T struct{ X int }

func Get() int { return 1 }
