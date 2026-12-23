package chainmid

import "github.com/podhmo/minigo/testdata/lazypin/chainleaf"

var inited bool

func init() { inited = true }

// Simple is the positive control: calling it initializes chainmid, but
// must not load chainleaf merely because sibling functions mention it.
func Simple() int { return 1 }

// Branch has chainleaf's value touch on a branch chosen by the caller.
func Branch(cond bool) int {
	if cond {
		return chainleaf.Get()
	}
	return 2
}

// TypeOnly touches chainleaf's type surface only: chainleaf is indexed
// but its initializer must not run.
func TypeOnly() int {
	var t chainleaf.T
	return t.X
}
