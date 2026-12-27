package pkglevel

import "github.com/podhmo/minigo/testdata/lazypin/depb"

// Sibling is never called: its file's import stays untouched while the
// other file runs.
func Sibling() int { return depb.Get() }
