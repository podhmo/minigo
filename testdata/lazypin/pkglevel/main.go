package pkglevel

import (
	"github.com/podhmo/minigo/testdata/lazypin/blankmid"
	"github.com/podhmo/minigo/testdata/lazypin/counter"
	"github.com/podhmo/minigo/testdata/lazypin/depa"
	"github.com/podhmo/minigo/testdata/lazypin/failmid"
	"github.com/podhmo/minigo/testdata/lazypin/failonce"
	"github.com/podhmo/minigo/testdata/lazypin/surface"
)

// Package-level variables initialize as in Go even when no function reads
// them, so depa is initialized; mentions inside function values and types
// are not reached.
var (
	started = depa.Next()
	_       = func() int { return surface.Get() }
	zero    surface.T
	table   = map[string]func() int{"get": func() int { return surface.Get() }}
)

type wrapper struct{ T surface.T }

func Plain() int { return 1 }

func ReadZero() int { return zero.X }

func CallTable(c bool) int {
	if c {
		return table["get"]()
	}
	return len(table)
}

func DepContinues() int { return depa.Next() }

func BlankType() int { return blankmid.T{X: 1}.X }

func BlankCall() int { return blankmid.Get() }

func FailMidType() int { return failmid.T{X: 1}.X }

func FailMidCall() int { return failmid.Get() }

func FailOnce() int { return failonce.Get() }

func FailOnceRecovered() (n int) {
	defer func() { recover(); n = counter.Count() }()
	return failonce.Get()
}

func Count() int { return counter.Count() }
