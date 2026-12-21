package vm

import (
	"go/ast"
	"strings"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
)

type hostSigPair struct {
	source string
	host   hostbridge.Type
}

type hostSigSeen map[hostSigPair]bool

// hostGenericInstName spells the instantiated reflect Name implied by the
// source instantiation's binds. Only package-free scalars and package-level
// named type arguments are spellable here; anything else reports ok=false
// so the structural compare can decide whether it has enough information.
func (v *VM) hostGenericInstName(rt hostbridge.Type, td *runtime.TypeDef) (string, bool) {
	if rt == nil || td == nil || len(td.OuterArgs) > 0 {
		return "", false
	}
	_, own := runtime.InstArgs(td)
	if len(own) == 0 {
		return "", false
	}
	args := make([]string, 0, len(own))
	for _, a := range own {
		if !a.Bound {
			return "", false
		}
		s, ok := v.hostSimpleTypeArgName(a.Value)
		if !ok {
			return "", false
		}
		args = append(args, s)
	}
	name := rt.Name()
	i := strings.IndexByte(name, '[')
	if i <= 0 {
		return "", false
	}
	return name[:i] + "[" + strings.Join(args, ",") + "]", true
}

func (v *VM) hostSimpleTypeArgName(x runtime.Value) (string, bool) {
	td, ok := x.(*runtime.TypeDef)
	if !ok || td == nil || td.Name == "" || len(td.OuterArgs) > 0 {
		return "", false
	}
	td = v.peelAlias(td)
	var base string
	if td.Pkg == nil {
		base = td.Name
		switch td.Name {
		case "byte":
			base = "uint8"
		case "rune":
			base = "int32"
		case "any":
			base = "interface {}"
		}
	} else {
		path := td.Pkg.Path
		local := td.Name
		if strings.HasPrefix(local, path+".") {
			local = local[len(path)+1:]
		} else if i := strings.LastIndexByte(local, '.'); i >= 0 {
			local = local[i+1:]
		}
		if path == "" || local == "" {
			return "", false
		}
		base = path + "." + local
	}
	if len(td.TParams) == 0 {
		return base, len(td.Binds) == 0
	}
	_, own := runtime.InstArgs(td)
	if len(own) == 0 {
		return "", false
	}
	args := make([]string, 0, len(own))
	for _, a := range own {
		if !a.Bound {
			return "", false
		}
		s, ok := v.hostSimpleTypeArgName(a.Value)
		if !ok {
			return "", false
		}
		args = append(args, s)
	}
	return base + "[" + strings.Join(args, ",") + "]", true
}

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
