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
func Install(bind stdlib.Bind) {
	tbl := mathRandGenEntries()
	// Read fills its caller-provided buffer; the generated reflection
	// wrapper would copy the script slice without writing the bytes back.
	tbl["Read"] = &runtime.BuiltinFunc{Name: "rand.Read", Target: rand.Read, Fn: func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("rand.Read needs 1 arg, got %d", len(args))
		}
		bs, commit := stdlib.BorrowBytes(args[0])
		n, err := rand.Read(bs)
		commit()
		return &runtime.Tuple{Elems: []runtime.Value{int64(n), stdlib.ErrVal(err)}}, nil
	}}
	tbl["Rand"] = stdlib.HostType("math/rand.Rand", func() any { return &rand.Rand{} })
	tbl["Zipf"] = stdlib.HostType("math/rand.Zipf", func() any { return &rand.Zipf{} })
	tbl["Source"] = &runtime.TypeDef{Name: "math/rand.Source", Kind: runtime.KindInterface, MReqs: []string{"Int63", "Seed"}}
	tbl["Source64"] = &runtime.TypeDef{Name: "math/rand.Source64", Kind: runtime.KindInterface, MReqs: []string{"Int63", "Seed", "Uint64"}}
	bind("math/rand", tbl)
}
