// Package blankmid imports a panicking package for its side effects only.
package blankmid

import _ "github.com/podhmo/minigo/testdata/lazypin/depc"

type T struct{ X int }

func Get() int { return 1 }
