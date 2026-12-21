package vm

import (
	"go/ast"

	"github.com/podhmo/minigo/internal/runtime"
)

// genericFuncTypeArgsVisible reports whether every bound type parameter
// occurs in the underlying function type. An unused parameter changes the
// instantiated type identity without changing that signature, so the
// structural compare alone cannot distinguish its arguments.
func genericFuncTypeArgsVisible(td *runtime.TypeDef, ft *ast.FuncType) bool {
	if td == nil || ft == nil || len(td.OuterArgs) > 0 {
		return false
	}
	for _, p := range td.TParams {
		if _, ok := td.Binds[p]; !ok || !typeExprUsesName(ft, p) {
			return false
		}
	}
	return true
}

func typeExprUsesName(e ast.Expr, name string) bool {
	switch t := ast.Unparen(e).(type) {
	case *ast.Ident:
		return t.Name == name
	case *ast.StarExpr:
		return typeExprUsesName(t.X, name)
	case *ast.ArrayType:
		return typeExprUsesName(t.Elt, name)
	case *ast.MapType:
		return typeExprUsesName(t.Key, name) || typeExprUsesName(t.Value, name)
	case *ast.ChanType:
		return typeExprUsesName(t.Value, name)
	case *ast.Ellipsis:
		return typeExprUsesName(t.Elt, name)
	case *ast.IndexExpr:
		return typeExprUsesName(t.X, name) || typeExprUsesName(t.Index, name)
	case *ast.IndexListExpr:
		if typeExprUsesName(t.X, name) {
			return true
		}
		for _, x := range t.Indices {
			if typeExprUsesName(x, name) {
				return true
			}
		}
	case *ast.FuncType:
		return fieldListUsesName(t.Params, name) || fieldListUsesName(t.Results, name)
	case *ast.StructType:
		return fieldListUsesName(t.Fields, name)
	case *ast.InterfaceType:
		return fieldListUsesName(t.Methods, name)
	}
	return false
}

func fieldListUsesName(fl *ast.FieldList, name string) bool {
	if fl == nil {
		return false
	}
	for _, f := range fl.List {
		if typeExprUsesName(f.Type, name) {
			return true
		}
	}
	return false
}
