package vm

import (
	"go/ast"
	"go/token"

	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/syntax"
)

// inferredPackageCallType names the result type of a direct same-package
// function call when that function has exactly one result. It only reads
// the callee's declaration: the point is to avoid executing the callee
// while deciding a package variable's zero type.
func inferredPackageCallType(p *runtime.Package, e ast.Expr) (ast.Expr, *syntax.File) {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok || p == nil || p.Index == nil {
		return nil, nil
	}
	id, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok {
		return nil, nil
	}
	fd := runtime.ConcreteIndex(p.Index).Funcs[id.Name]
	if fd == nil || fd.Func == nil || fd.Func.Type == nil || fd.Func.Type.TypeParams != nil {
		return nil, nil
	}
	results := fd.Func.Type.Results
	if results == nil || len(results.List) != 1 {
		return nil, nil
	}
	field := results.List[0]
	if len(field.Names) > 1 {
		return nil, nil
	}
	return field.Type, fd.File
}

// inferredPackageValueType is the small syntactic inference needed to give
// preinitialized storage the right zero in common declarations. Unknown
// shapes stay untyped rather than guessing.
func inferredPackageValueType(e ast.Expr) ast.Expr {
	switch x := ast.Unparen(e).(type) {
	case *ast.BasicLit:
		switch x.Kind {
		case token.INT:
			return ast.NewIdent("int")
		case token.CHAR:
			return ast.NewIdent("rune")
		case token.FLOAT:
			return ast.NewIdent("float64")
		case token.IMAG:
			return ast.NewIdent("complex128")
		case token.STRING:
			return ast.NewIdent("string")
		}
	case *ast.Ident:
		if x.Name == "true" || x.Name == "false" {
			return ast.NewIdent("bool")
		}
	case *ast.CompositeLit:
		return x.Type
	case *ast.TypeAssertExpr:
		return x.Type
	case *ast.UnaryExpr:
		if x.Op == token.AND {
			if lit, ok := ast.Unparen(x.X).(*ast.CompositeLit); ok && lit.Type != nil {
				return &ast.StarExpr{Star: x.OpPos, X: lit.Type}
			}
		}
		if x.Op == token.ADD || x.Op == token.SUB || x.Op == token.XOR {
			return inferredPackageValueType(x.X)
		}
	}
	return nil
}
