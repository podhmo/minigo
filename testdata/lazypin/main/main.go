package main

import (
	"github.com/podhmo/minigo/testdata/lazypin/chainmid"
	"github.com/podhmo/minigo/testdata/lazypin/depa"
	"github.com/podhmo/minigo/testdata/lazypin/depb"
	"github.com/podhmo/minigo/testdata/lazypin/depc"
	"github.com/podhmo/minigo/testdata/lazypin/oddname"
)

// UseOnlyA initializes depa on the call path; every other import stays
// inert even though sibling functions in this same file mention them.
func UseOnlyA() int {
	return depa.Next()
}

// TypeQueryOnly touches depb's type surface only: depb is indexed but
// its initializer must not run.
func TypeQueryOnly() int {
	var t depb.T
	return t.X
}

// MethodTouch calls a method declared in depb: the call itself is a
// value touch, so depb's initializer runs before the body.
func MethodTouch() int {
	var t depb.T
	return t.M()
}

// ValueMemberTouch reads depb's var member: depb's initializer runs.
func ValueMemberTouch() int {
	return depb.Touched
}

// Branch has depc's call on a caller-selected branch: depc must not be
// located or initialized while the branch is not executed.
func Branch(cond bool) int {
	if cond {
		return depc.Get()
	}
	return depa.Next()
}

// OddTypeOnly qualifies through oddname's real package clause name. The
// type touch indexes oddpkg but must not initialize it or load siblings.
func OddTypeOnly() int {
	var t oddpkg.T
	return t.X
}

type S struct{ X int }

func next() int { return 3 }

func add(a, b int) int { return a + b }

// Convert forces the strict-lazy conversion/call question for oddpkg.T
// into a hoisted call argument, then selects the converted value's field.
func Convert() int {
	s := S{X: 7}
	return add(oddpkg.T(s).X, next())
}

// ConvertDirect is the same deferred conversion shape through a normal
// package name; the bug is not specific to real-name imports.
func ConvertDirect() int {
	s := S{X: 7}
	return add(depb.T(s).X, next())
}

// UseChainMid initializes the transitive parent only. chainmid imports
// chainleaf, but Simple never reaches it.
func UseChainMid() int {
	return chainmid.Simple()
}

// ChainBranch forwards the caller's branch choice through chainmid, so
// the same entry point exercises both the unloaded and taken leaf paths.
func ChainBranch(cond bool) int {
	return chainmid.Branch(cond)
}

// ChainTypeOnly executes a transitive type-only query: chainleaf is
// indexed but its initializer must not run.
func ChainTypeOnly() int {
	return chainmid.TypeOnly()
}

type OddAliasType = oddpkg.T

// OddAlias qualifies through oddpkg's real package clause name behind a
// local type alias. The type touch indexes oddpkg but must not load siblings.
func OddAlias() int {
	var t OddAliasType
	return t.X
}

type OddWrapper struct{ oddpkg.T }

// OddPromoted reaches X through a promoted field of oddpkg.T. Resolving
// that shape may index oddpkg, but must not index sibling imports merely
// to compare their package clause names.
func OddPromoted() int {
	var t OddWrapper
	return t.X
}

func main() {}
