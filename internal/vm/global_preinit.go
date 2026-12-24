package vm

import (
	"go/ast"
	"go/token"

	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/syntax"
)

func (v *VM) bindGlobal(f *frame, name string, x runtime.Value, flags int32) {
	readonly := flags&bytecode.NewGlobalReadOnly != 0
	if old, ok := f.fn.Pkg.Globals.Get(name); ok {
		if c, isCell := old.(*runtime.Cell); isCell && c.Preinit {
			if flags&bytecode.NewGlobalNoInit == 0 {
				// The explicit initializer is the variable's one initialization:
				// it overwrites even a value published through the early cell.
				c.CancelLazy()
				c.Elem = valueCopy(x)
			} else {
				// A declaration without an initializer materializes the typed
				// zero now, unless an earlier read or write already did so.
				c.Prepare()
			}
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
	// ordinary member touch that would have initialized it. Reading or
	// taking a package var's address is itself a value touch, so complete
	// initialization here instead of treating the missing cell as absent.
	// EnsureReadyRun waits for another goroutine's in-progress
	// initialization; on the initializer's own goroutine it returns
	// without re-entering, and the storage is preinitialized below.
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
				return v.preinitGlobal(p, d), true
			}
		}
	}
	return nil, false
}

// preinitGlobal materializes the storage of a package-level variable first
// observed while its package is still initializing. Go allocates
// package-variable storage before initialization order runs; minigo keeps
// initialization lazy, so the cell appears here at the first operation that
// can observe the storage or its identity. The variable's initializer reuses
// the cell (see OpNewGlobal), preserving any published address.
func (v *VM) preinitGlobal(p *runtime.Package, d *index.Decl) *runtime.Cell {
	cell := &runtime.Cell{Elem: runtime.NIL, Preinit: true}
	state := &runtime.CellLazyState{CurrentGoroutine: goroutineID}
	// Preparation can run on a goroutine other than the VM that created
	// the cell, while a VM's frame and operand stacks are confined to their
	// own goroutine. Resolve on a fresh VM carrying only the same hooks.
	// The nil frame is deliberate: package-variable types use declaration
	// context, never the caller's function-local type bindings.
	hooks := v.H
	tracebackMode := v.tracebackMode
	state.PrepareHook = func(c *runtime.Cell) {
		zv := &VM{H: hooks, tracebackMode: tracebackMode}
		if td := zv.packageVarTypedef(p, d); td != nil {
			var zero runtime.Value
			if !state.Written() {
				zero = zv.zeroValue(nil, td)
			}
			state.Publish(c, td, zero)
		}
	}
	cell.Lazy = state
	p.Globals.Set(d.Name, cell)
	return cell
}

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

func (v *VM) packageVarTypedef(p *runtime.Package, d *index.Decl) *runtime.TypeDef {
	if v.H.DeferredType == nil || d == nil {
		return nil
	}
	vs, ok := d.Spec.(*ast.ValueSpec)
	if !ok {
		return nil
	}
	te := vs.Type
	typeFile := d.File
	if te == nil && len(vs.Values) == len(vs.Names) && d.NameIdx < len(vs.Values) {
		value := vs.Values[d.NameIdx]
		te = inferredPackageValueType(value)
		if te == nil {
			te, typeFile = inferredPackageCallType(p, value)
		}
	}
	if te == nil {
		return nil
	}
	ctx := &runtime.TypeDef{Pkg: p, File: typeFile}
	// DeferredType preserves leading pointer levels, unlike the
	// member-oriented ResolveType hook.
	td, err := v.H.DeferredType(&bytecode.CallSite{Expr: te, File: typeFile}, ctx)
	if err != nil {
		return nil
	}
	return td
}
