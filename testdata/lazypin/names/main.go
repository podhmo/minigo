// Package names selects on names that no import is known to bind, next to
// unaliased imports whose package name could turn out to be that name.
package names

import (
	"runtime"

	"github.com/podhmo/minigo/testdata/lazypin/oddname"
)

type counter struct{ n int }

func (c counter) get() int { return c.n }

var state = counter{n: 1}

func pass(n int) int { return n }

// PackageVar selects on a variable of this package, which cannot be an
// import.
func PackageVar() int { return pass(state.get()) + pass(state.n) }

// RealName selects on an import whose name differs from its path, so the
// imports before it are asked for theirs.
func RealName() int {
	var t oddpkg.T
	return t.X
}

func CPUs() bool { return runtime.NumCPU() > 0 }
