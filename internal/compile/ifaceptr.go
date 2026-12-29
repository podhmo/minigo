package compile

import (
	"go/ast"

	"github.com/podhmo/minigo/internal/runtime"
)

// twoWords reports whether x converts to a pointer to a struct type of this
// package that has two fields, both an unsafe.Pointer.
func (c *compiler) twoWords(x *ast.CallExpr) bool {
	star, ok := ast.Unparen(x.Fun).(*ast.StarExpr)
	if !ok || len(x.Args) != 1 || c.unsafeName() == "" || c.pkg == nil || c.pkg.Index == nil {
		return false
	}
	id, ok := star.X.(*ast.Ident)
	if !ok || c.fs.lookupBinding(id.Name) != nil {
		return false
	}
	td := runtime.ConcreteIndex(c.pkg.Index).Types[id.Name]
	if td == nil || td.Decl == nil {
		return false
	}
	spec, ok := td.Decl.Spec.(*ast.TypeSpec)
	if !ok {
		return false
	}
	st, ok := spec.Type.(*ast.StructType)
	if !ok || st.Fields == nil {
		return false
	}
	n := 0
	for _, f := range st.Fields.List {
		sel, ok := f.Type.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Pointer" {
			return false
		}
		if id, ok := sel.X.(*ast.Ident); !ok || id.Name != "unsafe" {
			return false
		}
		n += max(len(f.Names), 1)
	}
	return n == 2
}
