package compile

import (
	"go/ast"

	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/index"
)

func newGlobalFlags(isConst bool, vs *ast.ValueSpec, d *index.Decl) int {
	if isConst {
		return bytecode.NewGlobalReadOnly
	}
	// A //go:embed declaration has no source initializer, but compile
	// synthesizes one; it must overwrite preinitialized zero storage like
	// any other initializer.
	if len(vs.Values) == 0 && embedPatterns(d.Gen, vs) == nil {
		return bytecode.NewGlobalNoInit
	}
	return 0
}
