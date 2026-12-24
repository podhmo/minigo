package hostbridge

import (
	"go/ast"
	"go/token"

	"github.com/podhmo/minigo/internal/runtime"
)

// pureMethod reports whether a script method is a simple receiver-value
// computation. Unknown effects stay impure; type conversions are pure.
func pureMethod(m *runtime.Function) bool {
	if m == nil || m.Decl == nil || m.Decl.Body == nil {
		return false
	}
	pure := true
	ast.Inspect(m.Decl.Body, func(n ast.Node) bool {
		if !pure {
			return false
		}
		if effectfulNode(m, n) {
			pure = false
			return false
		}
		return true
	})
	return pure
}

// effectfulNode reports one AST node's direct state effect. Inspect still
// visits the node's children after a false result.
func effectfulNode(m *runtime.Function, n ast.Node) bool {
	switch x := n.(type) {
	case *ast.AssignStmt, *ast.IncDecStmt, *ast.SendStmt, *ast.GoStmt, *ast.DeferStmt, *ast.SelectStmt:
		return true
	case *ast.CallExpr:
		return !typeConversionCall(m, x)
	case *ast.RangeStmt:
		return x.Tok == token.ASSIGN || !rangeKnownNonChannel(m, x.X, x)
	case *ast.UnaryExpr:
		return x.Op == token.ARROW
	}
	return false
}

func typeSpecOf(m *runtime.Function, name string) *ast.TypeSpec {
	if m == nil || m.Pkg == nil || m.Pkg.Index == nil {
		return nil
	}
	return runtime.ConcreteIndex(m.Pkg.Index).TypeSpec(name)
}

func scalarTypeName(name string) bool {
	switch name {
	case "bool", "string", "byte", "rune",
		"int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
		"float32", "float64", "complex64", "complex128":
		return true
	}
	return false
}

// typeExprMatches follows named types until match; unknown shapes are false.
func typeExprMatches(m *runtime.Function, x ast.Expr, seen map[string]bool, match func(ast.Expr) bool) bool {
	if match(x) {
		return true
	}
	switch x := x.(type) {
	case *ast.ParenExpr:
		return typeExprMatches(m, x.X, seen, match)
	case *ast.Ident:
		if seen[x.Name] {
			return false
		}
		ts := typeSpecOf(m, x.Name)
		if ts == nil {
			return false
		}
		seen[x.Name] = true
		return typeExprMatches(m, ts.Type, seen, match)
	}
	return false
}

// scalarTypeExpr reports whether x is a predeclared scalar or a package
// type whose underlying type resolves to one.
func scalarTypeExpr(m *runtime.Function, x ast.Expr, seen map[string]bool) bool {
	return typeExprMatches(m, x, seen, func(x ast.Expr) bool {
		id, ok := x.(*ast.Ident)
		return ok && scalarTypeName(id.Name)
	})
}

// receiverShadowed reports whether an inner declaration can make the
// receiver spelling resolve to something else. It is conservative across
// scopes because hostbridge deliberately avoids a type-checking pass.
func receiverShadowed(m *runtime.Function, name string, exclude *ast.RangeStmt) bool {
	if name == "" || m == nil || m.Decl == nil || m.Decl.Body == nil {
		return true
	}
	shadowed := false
	ast.Inspect(m.Decl.Body, func(n ast.Node) bool {
		if shadowed {
			return false
		}
		has := func(names ...string) bool {
			for _, got := range names {
				if got == name {
					return true
				}
			}
			return false
		}
		switch x := n.(type) {
		case *ast.ValueSpec:
			for _, n := range x.Names {
				shadowed = shadowed || has(n.Name)
			}
		case *ast.TypeSpec:
			shadowed = shadowed || has(x.Name.Name)
		case *ast.RangeStmt:
			if x != exclude && x.Tok == token.DEFINE {
				for _, e := range []ast.Expr{x.Key, x.Value} {
					if id, ok := e.(*ast.Ident); ok {
						shadowed = shadowed || has(id.Name)
					}
				}
			}
		case *ast.FuncLit:
			if x.Type.Params != nil {
				for _, f := range x.Type.Params.List {
					for _, n := range f.Names {
						shadowed = shadowed || has(n.Name)
					}
				}
			}
		}
		return !shadowed
	})
	return shadowed
}

func unparen(x ast.Expr) ast.Expr {
	for {
		p, ok := x.(*ast.ParenExpr)
		if !ok {
			return x
		}
		x = p.X
	}
}

func receiverName(m *runtime.Function) string {
	if m == nil || m.Decl == nil || m.Decl.Recv == nil || len(m.Decl.Recv.List) == 0 {
		return ""
	}
	for _, n := range m.Decl.Recv.List[0].Names {
		return n.Name
	}
	return ""
}

func receiverFieldType(m *runtime.Function, name string) (ast.Expr, bool) {
	ts := typeSpecOf(m, m.Recv)
	if ts == nil {
		return nil, false
	}
	st, ok := ts.Type.(*ast.StructType)
	if !ok {
		return nil, false
	}
	for _, f := range st.Fields.List {
		for _, n := range f.Names {
			if n.Name == name {
				return f.Type, true
			}
		}
	}
	return nil, false
}

// nonChannelTypeExpr reports whether x is known not to be a channel.
// Unknown shapes are false so ranging over them stays conservative.
func nonChannelTypeExpr(m *runtime.Function, x ast.Expr, seen map[string]bool) bool {
	return typeExprMatches(m, x, seen, func(x ast.Expr) bool {
		switch x.(type) {
		case *ast.ArrayType, *ast.MapType:
			return true
		}
		return false
	})
}

// rangeKnownNonChannel recognizes the common receiver-field shape
// `range p.Items` when the field is statically a slice, array, or map.
func rangeKnownNonChannel(m *runtime.Function, x ast.Expr, exclude ...*ast.RangeStmt) bool {
	sel, ok := unparen(x).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	recv, ok := sel.X.(*ast.Ident)
	name := receiverName(m)
	if !ok || recv.Name != name || receiverShadowed(m, name, exclude[0]) {
		return false
	}
	typ, ok := receiverFieldType(m, sel.Sel.Name)
	return ok && nonChannelTypeExpr(m, typ, map[string]bool{})
}

func predeclaredTypeName(name string) bool {
	return scalarTypeName(name) || name == "any" || name == "error"
}

// typeConversionCall reports whether call is a conversion rather than a
// function invocation. Conversions can allocate, but they do not mutate
// script state, so they do not make a getter impure.
func typeConversionCall(m *runtime.Function, call *ast.CallExpr) bool {
	if len(call.Args) != 1 {
		return false
	}
	id, ok := call.Fun.(*ast.Ident)
	if !ok || receiverShadowed(m, id.Name, nil) {
		return false
	}
	if predeclaredTypeName(id.Name) || typeSpecOf(m, id.Name) != nil {
		return true
	}
	for _, name := range m.TParams {
		if id.Name == name {
			return true
		}
	}
	return false
}

// refreshableMethod is a pure method whose result cannot drag another
// struct projection — and that projection's eager methods — into the
// refresh. Composite results are left at their first projection.
func refreshableMethod(m *runtime.Function) bool {
	if !pureMethod(m) || m.Decl.Type == nil || m.Decl.Type.Results == nil {
		return false
	}
	results := m.Decl.Type.Results.List
	if len(results) != 1 && len(results) != 2 {
		return false
	}
	for _, r := range results {
		if len(r.Names) > 1 {
			return false
		}
	}
	if !scalarTypeExpr(m, results[0].Type, map[string]bool{}) {
		return false
	}
	if len(results) == 2 {
		id, ok := results[1].Type.(*ast.Ident)
		return ok && id.Name == "error"
	}
	return true
}

// noteImpureMethodCallback marks the mutation barrier for a method call
// that may write. Expression-only methods cannot mutate state, so their
// refresh does not make the projection stale again.
func (m *Marshal) noteImpureMethodCallback(f *runtime.Function) {
	if !pureMethod(f) {
		m.noteScriptCallback()
	}
}
