package vm

import (
	"go/ast"
	"go/token"

	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
)

func (v *VM) bindGlobal(f *frame, name string, x runtime.Value, readonly bool) {
	if old, ok := f.fn.Pkg.Globals.Get(name); ok {
		if c, isCell := old.(*runtime.Cell); isCell && c.Preinit {
			c.Elem = valueCopy(x)
			c.ReadOnly = readonly
			c.Preinit = false
			return
		}
	}
	f.fn.Pkg.Globals.Set(name, &runtime.Cell{Elem: valueCopy(x), ReadOnly: readonly})
}

func (v *VM) globalRef(f *frame, name string) (*runtime.Cell, bool) {
	if old, ok := f.fn.Pkg.Globals.Get(name); ok {
		if c, isCell := old.(*runtime.Cell); isCell {
			return c, true
		}
	}
	// A method value or host callback can enter package code before the
	// ordinary member touch that would have initialized it. Taking a
	// package var's address is itself a value touch, so complete
	// initialization here instead of treating the missing cell as
	// unaddressable. EnsureReadyRun waits for another goroutine's
	// in-progress initialization; on the initializer's own goroutine it
	// returns without re-entering, and the storage is preinitialized below.
	if p := f.fn.Pkg; p != nil && p.Index != nil && !p.LazyInit {
		if d, ok := runtime.ConcreteIndex(p.Index).Lookup(name); ok && d.Kind == index.VarDecl {
			if err := runtime.EnsureReadyRun(p, v.runInit); err != nil {
				f.trapErr(err)
			}
			if old, ok := p.Globals.Get(name); ok {
				if c, isCell := old.(*runtime.Cell); isCell {
					return c, true
				}
			}
			if p.State() == runtime.Initializing {
				return v.preinitGlobal(f, p, d), true
			}
		}
	}
	return nil, false
}

// preinitGlobal materializes the storage of a package-level variable whose
// address is taken while its package is still initializing. Go allocates
// package-variable storage before initialization order runs; minigo keeps
// initialization lazy, so the cell appears here at the first operation that
// can observe the storage identity. The variable's initializer reuses the
// cell (see OpNewGlobal), preserving the published address.
func (v *VM) preinitGlobal(f *frame, p *runtime.Package, d *index.Decl) *runtime.Cell {
	cell := &runtime.Cell{Elem: runtime.NIL, Preinit: true}
	if td := v.packageVarTypedef(p, d); td != nil {
		cell.Elem = v.zeroValue(f, td)
		cell.Typ = td
	}
	p.Globals.Set(d.Name, cell)
	return cell
}

func (v *VM) packageVarTypedef(p *runtime.Package, d *index.Decl) *runtime.TypeDef {
	if v.H.ResolveType == nil || d == nil {
		return nil
	}
	vs, ok := d.Spec.(*ast.ValueSpec)
	if !ok {
		return nil
	}
	te := vs.Type
	if te == nil && len(vs.Values) == len(vs.Names) && d.NameIdx < len(vs.Values) {
		te = inferredPackageValueType(vs.Values[d.NameIdx])
	}
	if te == nil {
		return nil
	}
	ctx := &runtime.TypeDef{Pkg: p, File: d.File}
	td, err := v.H.ResolveType(ctx, te)
	if err != nil || td == nil {
		return nil
	}
	// ResolveTypeRef answers the embedded/base type for member lookup and
	// strips stars. Storage type needs the pointer chain put back.
	x := te
	n := 0
	for {
		for {
			par, ok := x.(*ast.ParenExpr)
			if !ok {
				break
			}
			x = par.X
		}
		st, ok := x.(*ast.StarExpr)
		if !ok {
			break
		}
		n++
		x = st.X
	}
	for ; n > 0; n-- {
		td = &runtime.TypeDef{Kind: runtime.KindPointer, Elem: td, Anon: te, Pkg: p, File: d.File}
	}
	return td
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
	case *ast.BinaryExpr:
		if lt := inferredPackageValueType(x.X); lt != nil {
			return lt
		}
		return inferredPackageValueType(x.Y)
	}
	return nil
}
