// names.go reports names that will not resolve. The interpreter looks
// identifiers and package members up when it reaches them, so a misspelled
// one in a branch that seldom runs stays silent until then. Listing the
// traps of a strict compile does not find them, for the same reason.

package vet

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"

	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/syntax"
)

// fileImports is what the import declarations of a file mean for its names.
type fileImports struct {
	paths map[string]string // local name -> import path
	dots  []string          // paths of dot imports
	// unnamed is set when an unaliased import cannot be located: its
	// package may have any name.
	unnamed bool
}

// scanNames reports the identifiers of sf that nothing declares and the
// members its imports do not have. It says nothing where an answer depends on
// a package that cannot be read.
func scanNames(ctx context.Context, p *runtime.Package, sf *syntax.File, imports fileImports, deps Deps, out *[]Result) {
	src := sf.Src
	if src == nil {
		var err error
		if src, err = os.ReadFile(sf.Name); err != nil {
			return
		}
	}
	// The engine's trees have no object resolution, which is exactly the
	// scope analysis needed here: Unresolved holds what neither a scope of
	// the file nor its own package-level declarations bind.
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, sf.Name, src, 0)
	if err != nil {
		return
	}
	unresolved := map[*ast.Ident]bool{}
	for _, id := range f.Unresolved {
		unresolved[id] = true
	}

	dotNames, dotsKnown := map[string]bool{}, true
	for _, path := range imports.dots {
		names, ok := memberNames(ctx, path, deps)
		if !ok {
			dotsKnown = false
		}
		for _, name := range names {
			dotNames[name] = true
		}
	}
	own := runtime.ConcreteIndex(p.Index)
	declared := func(name string) bool {
		if _, ok := own.Lookup(name); ok {
			return true
		}
		return dotNames[name] || syntax.IsPredeclaredType(name) || syntax.IsPredeclaredValue(name) || deps.Builtin(name)
	}

	report := func(pos token.Pos, call, resolved string, why Reason) {
		*out = append(*out, Result{Kind: KindUndefined, Pos: fset.Position(pos), Call: call, Resolved: resolved, Reason: why})
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			// a special form gets its arguments as syntax
			if sel, ok := callee(n).(*ast.SelectorExpr); ok {
				if x, ok := sel.X.(*ast.Ident); ok && unresolved[x] && deps.Special(imports.paths[x.Name], sel.Sel.Name) {
					return false
				}
			}
		case *ast.CompositeLit:
			markKeys(n, n.Type, unresolved)
		case *ast.SelectorExpr:
			x, ok := n.X.(*ast.Ident)
			if !ok || !unresolved[x] || declared(x.Name) {
				return true
			}
			path, ok := imports.paths[x.Name]
			if !ok {
				if !imports.unnamed && dotsKnown {
					report(x.Pos(), x.Name, x.Name, ReasonUndefined)
				}
				return false
			}
			if why := missingMember(ctx, path, n.Sel.Name, deps); why != "" {
				report(n.Sel.Pos(), x.Name+"."+n.Sel.Name, path+"."+n.Sel.Name, why)
			}
			return false
		case *ast.Ident:
			if !unresolved[n] || declared(n.Name) || !dotsKnown {
				return true
			}
			if _, isImport := imports.paths[n.Name]; !isImport && !imports.unnamed {
				report(n.Pos(), n.Name, n.Name, ReasonUndefined)
			}
		}
		return true
	})
}

// callee returns the function of a call without parentheses and type
// arguments, as the compiler looks for a special form.
func callee(call *ast.CallExpr) ast.Expr {
	fun := call.Fun
	for {
		switch x := fun.(type) {
		case *ast.ParenExpr:
			fun = x.X
		case *ast.IndexExpr:
			fun = x.X
		case *ast.IndexListExpr:
			fun = x.X
		default:
			return fun
		}
	}
}

// markKeys adds the unresolved keys of a literal of type typ. The parser
// leaves a key out of File.Unresolved because it may be a field name, which it
// is not when the type is spelled as a map, slice or array.
func markKeys(lit *ast.CompositeLit, typ ast.Expr, unresolved map[*ast.Ident]bool) {
	var keyType, elem ast.Expr
	switch t := ast.Unparen(typ).(type) {
	case *ast.MapType:
		keyType, elem = t.Key, t.Value
	case *ast.ArrayType:
		elem = t.Elt
	default:
		return
	}
	// a nested literal may leave its type out
	nested := func(e, typ ast.Expr) {
		if in, ok := e.(*ast.CompositeLit); ok && in.Type == nil && typ != nil {
			if ptr, ok := ast.Unparen(typ).(*ast.StarExpr); ok {
				typ = ptr.X
			}
			markKeys(in, typ, unresolved)
		}
	}
	for _, e := range lit.Elts {
		if kv, ok := e.(*ast.KeyValueExpr); ok {
			if id, ok := kv.Key.(*ast.Ident); ok && id.Obj == nil {
				unresolved[id] = true
			}
			nested(kv.Key, keyType)
			e = kv.Value
		}
		nested(e, elem)
	}
}

// missingMember returns why path.name does not resolve, or "" when it does
// or when the package cannot be read.
func missingMember(ctx context.Context, path, name string, deps Deps) Reason {
	if path == "C" || deps.Special(path, name) {
		return ""
	}
	if !token.IsExported(name) {
		return ReasonUnexported
	}
	_, bound := deps.Bound(path)
	if bound && deps.Registered(path, name) {
		return ""
	}
	p, err := deps.Source(ctx, path)
	if err != nil || p == nil || p.Index == nil {
		if bound {
			return ReasonUndefined
		}
		return ""
	}
	d, ok := runtime.ConcreteIndex(p.Index).Lookup(name)
	switch {
	case !ok:
		return ReasonUndefined
	case bound && d.Kind != index.TypeDecl:
		return ReasonUnbound
	}
	// A type without a binding works where it is only spelled, as in
	// `func run(*exec.Cmd)`.
	return ""
}

// memberNames lists what a dot import of path declares.
func memberNames(ctx context.Context, path string, deps Deps) ([]string, bool) {
	if names, ok := deps.Bound(path); ok {
		return names, true
	}
	p, err := deps.Source(ctx, path)
	if err != nil || p == nil || p.Index == nil {
		return nil, false
	}
	var names []string
	for _, d := range runtime.ConcreteIndex(p.Index).Decls {
		if token.IsExported(d.Name) {
			names = append(names, d.Name)
		}
	}
	return names, true
}
