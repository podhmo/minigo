// Package failmid is healthy itself, but its initializer needs a package
// whose initializer panics.
package failmid

import "github.com/podhmo/minigo/testdata/lazypin/depc"

var V = depc.Get()

type T struct{ X int }

func Get() int { return 1 }
