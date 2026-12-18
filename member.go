package minigo

import (
	"context"

	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
)

// Member returns one package member without running it. Reading a function
// or type does not initialize the package. Var and const reads keep the
// package's value semantics. Use [Engine.Call] when Go's initialization
// guarantee is needed.
func (e *Engine) Member(ctx context.Context, ref, name string) (runtime.Value, error) {
	pkg, err := e.Package(ctx, ref)
	if err != nil {
		return nil, err
	}
	runtime.WaitIndexed(pkg)
	// Package.Member treats a missing function as a value touch under the
	// default init mode. Engine.Member is an inspection API, so materialize
	// a missing source function directly before falling back to value
	// semantics for vars, consts, and members already bound in Globals.
	if pkg.Index != nil && pkg.State() != runtime.Failed {
		if _, bound := pkg.Globals.Get(name); !bound {
			if d, ok := runtime.ConcreteIndex(pkg.Index).Lookup(name); ok && d.Kind == index.FuncDecl {
				return e.materialize(pkg, d)
			}
		}
	}
	return runtime.Member(pkg, name, e.materialize)
}
