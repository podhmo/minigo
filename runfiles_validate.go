package minigo

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"strings"

	"github.com/podhmo/minigo/resolve"
	"github.com/podhmo/minigo/internal/runtime"
)

// callValidatedMain applies the command-line-arguments compile checks that
// lazy member compilation would otherwise never reach, then dispatches Call.
func (e *Engine) callValidatedMain(ctx context.Context, pkg *runtime.Package, fnName string, args ...runtime.Value) (runtime.Value, error) {
	// A program spelled as named .go files cannot carry the assembly or cgo
	// file that would implement a bodiless declaration, so gc rejects such a
	// declaration even when main never calls it. //go:linkname remains the
	// toolchain-supported exception.
	if strings.HasPrefix(pkg.Path, resolve.FileImportPrefix) {
		if err := validateFileProgramBodies(pkg); err != nil {
			return nil, err
		}
	}
	return e.Call(ctx, pkg, fnName, args...)
}

func validateFileProgramBodies(pkg *runtime.Package) error {
	var b strings.Builder
	for _, sf := range pkg.Files {
		linknamed := map[string]bool{}
		for _, group := range sf.AST.Comments {
			for _, c := range group.List {
				fields := strings.Fields(c.Text)
				if len(fields) > 1 && fields[0] == "//go:linkname" {
					linknamed[fields[1]] = true
				}
			}
		}
		for _, decl := range sf.AST.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body != nil || linknamed[fn.Name.Name] {
				continue
			}
			fmt.Fprintf(&b, "%s: missing function body\n", pkg.Fset.Position(fn.Name.Pos()))
		}
	}
	if b.Len() == 0 {
		return nil
	}
	return errors.New(strings.TrimSuffix(b.String(), "\n"))
}
