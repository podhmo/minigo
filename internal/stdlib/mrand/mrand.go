//lint:file-ignore SA1019 math/rand is bound for source parity, including its deprecated package-level API.

package mrand

import (
	"fmt"
	"math/rand"

	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

// Install binds math/rand so callers use the host PRNG instead of
// interpreting the package's locked global source and seeding internals.
//
// lang is the language version of the main module, "" when unknown.
func Install(bind stdlib.Bind, lang string) {
	tbl := mathRandGenEntries()
	tbl["Read"] = read(rand.Read)
	if seedWorks(lang) {
		seedable(tbl)
	}
	tbl["Rand"] = stdlib.HostType("math/rand.Rand", func() any { return &rand.Rand{} })
	tbl["Zipf"] = stdlib.HostType("math/rand.Zipf", func() any { return &rand.Zipf{} })
	tbl["Source"] = stdlib.InterfaceType[rand.Source]("math/rand.Source")
	tbl["Source64"] = stdlib.InterfaceType[rand.Source64]("math/rand.Source64")
	bind("math/rand", tbl)
}

// read is rand.Read over fill. It fills its caller-provided buffer; the
// generated reflection wrapper would copy the script slice without writing
// the bytes back.
func read(fill func([]byte) (int, error)) *runtime.BuiltinFunc {
	return &runtime.BuiltinFunc{Name: "rand.Read", Target: fill, Fn: func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("rand.Read needs 1 arg, got %d", len(args))
		}
		bs, commit := stdlib.BorrowBytes(args[0])
		n, err := fill(bs)
		commit()
		return &runtime.Tuple{Elems: []runtime.Value{int64(n), stdlib.ErrVal(err)}}, nil
	}}
}
