package vm

import (
	"go/ast"
	"strings"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
)

// funcTypeFitsHost compares a source function signature with a host
// reflect func type, including parameter and result type identity and
// variadicness.
func (v *VM) funcTypeFitsHostSeen(from *runtime.TypeDef, sig *ast.FuncType, mt hostbridge.Type, seen hostSigSeen) bool {
	if mt.Kind() != hostbridge.KindFunc {
		return false
	}
	params, results := sigExprs(sig.Params), sigExprs(sig.Results)
	if len(params) != mt.NumIn() || len(results) != mt.NumOut() {
		return false
	}
	varReq := false
	if sig.Params != nil && len(sig.Params.List) > 0 {
		_, varReq = sig.Params.List[len(sig.Params.List)-1].Type.(*ast.Ellipsis)
	}
	if varReq != mt.IsVariadic() {
		return false
	}
	for i, e := range params {
		if !v.sigTypeFitsHostSeen(from, e, mt.In(i), seen) {
			return false
		}
	}
	for i, e := range results {
		if !v.sigTypeFitsHostSeen(from, e, mt.Out(i), seen) {
			return false
		}
	}
	return true
}

// sigExprs flattens a field list to one type expr per position —
// `func(a, b int)` yields int twice, and a variadic `...T` spells its
// element as the slice the reflect signature carries.
func sigExprs(fl *ast.FieldList) []ast.Expr {
	if fl == nil {
		return nil
	}
	var out []ast.Expr
	for _, f := range fl.List {
		t := f.Type
		if el, ok := t.(*ast.Ellipsis); ok {
			t = &ast.ArrayType{Lbrack: el.Pos(), Elt: el.Elt}
		}
		n := len(f.Names)
		if n == 0 {
			n = 1
		}
		for j := 0; j < n; j++ {
			out = append(out, t)
		}
	}
	return out
}

// hostGenericOriginMatch reports whether rt is a host instantiation of
// the generic source typedef td. reflect encodes the arguments in the
// instantiation's Name but exposes no type-argument accessor, so only
// the origin head and package path are compared here; the caller checks
// the encoded arguments and specialized underlying signature.
func hostGenericOriginMatch(rt hostbridge.Type, td *runtime.TypeDef) bool {
	if rt == nil || td == nil || td.Pkg == nil {
		return false
	}
	name := rt.Name()
	i := strings.IndexByte(name, '[')
	return i > 0 && name[:i] == td.Name && rt.PkgPath() == td.Pkg.Path
}
