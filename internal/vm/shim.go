package vm

import (
	"go/ast"

	"github.com/podhmo/minigo/internal/runtime"
)

// skippableShim reports whether a call of the bodiless fn may do nothing,
// which only some functions of the standard library may.
func skippableShim(fn *runtime.Function) bool {
	if fn.Pkg != nil && !fn.Pkg.Standard {
		return false // written in assembly: the caller needs what it does
	}
	t := fn.Decl.Type
	if t == nil {
		return true
	}
	if t.Results != nil && len(t.Results.List) > 0 {
		return false
	}
	for _, p := range t.Params.List {
		if _, isFunc := p.Type.(*ast.FuncType); isFunc {
			return false
		}
	}
	// it waits for the other goroutines of a bubble, which Run has to start
	return fn.Pkg == nil || fn.Pkg.Path != "internal/synctest"
}
