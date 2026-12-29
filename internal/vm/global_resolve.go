package vm

import (
	"fmt"
	"go/ast"
	"go/token"
	"strings"

	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/syntax"
)

// resolveGlobal resolves a name in file scope order: imports, package
// globals (including lazily materialized decls), dot imports, builtins.
func (v *VM) resolveGlobal(f *frame, name string) runtime.Value {
	mv, err := v.resolveGlobalMode(f, name, false)
	if err != nil {
		f.trapErr(err)
	}
	return mv
}

// globalSlot is a cached OpGlobal resolution, valid while the
// package's Globals generation is unchanged. A package var caches its
// cell (read live); everything else caches the resolved value.
type globalSlot struct {
	env  *runtime.Env
	gen  uint64
	cell *runtime.Cell
	val  runtime.Value
}

// newGlobalSlot returns the slot for a name that resolved to val, read from
// cell when it is a variable. The slot of a variable leaves val out: keeping
// it would hold the value in memory after the variable is assigned another.
func newGlobalSlot(env *runtime.Env, gen uint64, cell *runtime.Cell, val runtime.Value) *globalSlot {
	if cell != nil {
		val = nil
	}
	return &globalSlot{env: env, gen: gen, cell: cell, val: val}
}

// resolveGlobalSite resolves name like resolveGlobal and, when the
// resolution only depends on state that bumps the package's Globals
// generation, records it in site.
func (v *VM) resolveGlobalSite(f *frame, name string, qualifier bool, site *bytecode.GlobalSite) runtime.Value {
	env := f.fn.Pkg.Globals
	// read the generation first: a change during resolution (a lazy
	// materialization, another goroutine's Set) leaves the slot stale
	// on arrival, so the next read resolves again.
	gen := env.Gen()
	val, cell, cacheable, err := v.resolveGlobalKindMode(f, name, qualifier)
	if err != nil {
		f.trapErr(err)
	}
	if cacheable {
		site.Cache.Store(newGlobalSlot(env, gen, cell, val))
	}
	return val
}

// resolveGlobalE is resolveGlobal without the trap: failures return as
// errors so callers (e.g. SpecialContext.Resolve) can report them.
func (v *VM) resolveGlobalE(f *frame, name string) (runtime.Value, error) {
	return v.resolveGlobalMode(f, name, false)
}

func (v *VM) resolveGlobalMode(f *frame, name string, qualifier bool) (runtime.Value, error) {
	val, _, _, err := v.resolveGlobalKindMode(f, name, qualifier)
	return val, err
}

// resolveGlobalKind is resolveGlobalE that also reports whether the
// result may be cached per site (see globalSlot) and, for a package
// var, the cell it was read from. File scopes, imports and the package
// index are covered by Env.Touch at their edit sites; dot-imported
// names read another package's env, so they are never cached.
func (v *VM) resolveGlobalKind(f *frame, name string) (val runtime.Value, cell *runtime.Cell, cacheable bool, err error) {
	return v.resolveGlobalKindMode(f, name, false)
}

func (v *VM) resolveGlobalKindMode(f *frame, name string, qualifier bool) (val runtime.Value, cell *runtime.Cell, cacheable bool, err error) {
	pkg := f.fn.Pkg
	file := fileOf(f, pkg)
	// 0. compiler-minted `.imp:` qualifiers: a re-scoped type spelling
	// carries the import's path in the name — the file scope never
	// declares it, the registry does.
	if strings.HasPrefix(name, ".imp:") {
		if ref := runtime.SynthImportRef(name); ref != nil {
			return ref, nil, true, nil
		}
	}
	// 1. file imports
	if file != nil {
		if ref, ok := pkg.Scopes[file][name]; ok {
			return ref, nil, true, nil
		}
	}
	// 2. package globals / lazy members
	if gv, ok := pkg.Globals.Get(name); ok {
		if c, isCell := gv.(*runtime.Cell); isCell {
			return c.Value(), c, true, nil
		}
		return gv, nil, true, nil
	}
	if pkg.Index != nil {
		if d, ok := runtime.ConcreteIndex(pkg.Index).Lookup(name); ok {
			if d.Kind == index.VarDecl {
				if c, ok := v.globalRef(f, name); ok {
					return c.Value(), c, true, nil
				}
			}
			if d.Kind == index.ConstDecl && !constOnlyFrame(f) && v.needsReady(pkg) {
				// a function value can run while another goroutine
				// initializes its package, before the constant is bound.
				if err := v.ensureReadyFor(pkg, true); err != nil {
					return nil, nil, false, err
				}
				if pkg.State() == runtime.Initializing {
					// This initializer cannot wait for that one. Constants
					// do not depend on it.
					_ = runtime.EnsureConstsRun(pkg, v.runInit)
				}
				if gv, ok := pkg.Globals.Get(name); ok {
					if c, isCell := gv.(*runtime.Cell); isCell {
						return c.Value(), c, true, nil
					}
					return gv, nil, true, nil
				}
				if pkg.State() == runtime.Initializing {
					return nil, nil, false, fmt.Errorf("initialization cycle: %s.%s is not bound yet", pkg.Name, name)
				}
			}
			mv, err := v.H.Materialize(pkg, d)
			if err != nil {
				return nil, nil, false, fmt.Errorf("materialize %s: %s", name, err)
			}
			pkg.Globals.Set(name, mv)
			return mv, nil, false, nil
		}
	}
	// 2.5 unnamed imports whose package name differs from the path's
	// last element: Scopes keys on the path basename, so `foo.V` misses
	// when the package clause says `package realname`. LocateName reads
	// only the package clause; materializing every import here would
	// index untouched packages merely because a builtin missed earlier
	// scopes.
	if qualifier && file != nil {
		for _, ref := range pkg.Imports[file] {
			if ref.Alias != "" {
				continue
			}
			if runtime.ImportPackageName(ref) == name {
				return ref, nil, true, nil
			}
		}
	}
	// 3. dot imports: index without initializing, then initialize the package
	// only when the requested name exists there.
	imported, err := v.dotImported(f, name)
	if err != nil {
		return nil, nil, false, err
	}
	if imported != nil {
		mv, err := v.memberOf(imported, name, constOnlyFrame(f))
		if err != nil {
			return nil, nil, false, fmt.Errorf("dot import %s: %w", imported.Path, err)
		}
		if c, isCell := mv.(*runtime.Cell); isCell {
			return c.Value(), nil, false, nil
		}
		if _, cached := imported.Globals.Get(name); !cached {
			imported.Globals.Set(name, mv) // see importMember
		}
		return mv, nil, false, nil
	}
	// 4. builtins
	if bv, ok := v.H.Builtin(name); ok {
		// a dot import could still gain the name later (another
		// package's env, invisible to this package's generation).
		cacheable = true
		if file != nil {
			for _, ref := range pkg.Imports[file] {
				if ref.Alias == "." {
					cacheable = false
					break
				}
			}
		}
		return bv, nil, cacheable, nil
	}
	return nil, nil, false, &runtime.UndefinedError{
		Reason:     fmt.Sprintf("undefined: %s", name),
		Candidates: v.undefinedGlobalCandidates(f, name),
	}
}

// dotImported returns the package that f's file imports with a dot and that
// declares name, or nil.
func (v *VM) dotImported(f *frame, name string) (*runtime.Package, error) {
	pkg := f.fn.Pkg
	file := fileOf(f, pkg)
	if file == nil {
		return nil, nil
	}
	var imported *runtime.Package
	for _, ref := range pkg.Imports[file] {
		if ref.Alias != "." || !token.IsExported(name) && !ref.AllNames {
			continue
		}
		p, err := runtime.MaterializeImport(ref)
		if err != nil {
			return nil, fmt.Errorf("dot import %s: %s", ref.Path, err)
		}
		_, found := p.Globals.Get(name)
		if !found && p.Index != nil {
			_, found = runtime.ConcreteIndex(p.Index).Lookup(name)
		}
		if !found {
			continue
		}
		if imported != nil {
			return nil, fmt.Errorf("ambiguous dot-imported name: %s", name)
		}
		imported = p
	}
	return imported, nil
}

// importGlobalCell resolves &pkg.name to the package global's storage
// cell. A host binding's variable (os.Stderr) sits in its package without
// one; it moves into a cell the first time a script takes its address, so
// that every `&os.Stderr` is one pointer and shares later assignments. The
// result is nil for a member that is no variable, and for a host binding
// unless move is set.
func (v *VM) importGlobalCell(f *frame, b *runtime.ImportRef, name string, move bool) *runtime.Cell {
	if !token.IsExported(name) && !b.AllNames {
		f.trap("cannot refer to unexported name %s.%s", b.Path, name)
	}
	p, err := runtime.MaterializeImport(b)
	if err != nil {
		f.trap("import %s: %s", b.Path, err)
	}
	if !move {
		mv, err := v.memberOf(p, name)
		if err != nil {
			f.trapErr(filterUndefinedCandidates(err, !b.AllNames))
		}
		c, _ := mv.(*runtime.Cell)
		return c
	}
	c, err := v.packageCell(p, name)
	if err != nil {
		f.trapErr(filterUndefinedCandidates(err, !b.AllNames))
	}
	return c
}

// packageCell returns the cell of the variable name of p, or nil when name is
// no variable.
func (v *VM) packageCell(p *runtime.Package, name string) (*runtime.Cell, error) {
	mv, err := v.memberOf(p, name)
	if err != nil {
		return nil, err
	}
	switch mv.(type) {
	case *runtime.Cell:
	case nil, *runtime.BuiltinFunc, *runtime.Function, *runtime.TypeDef, *runtime.UConst:
		return nil, nil
	default:
		return p.Globals.CellOf(name), nil
	}
	return mv.(*runtime.Cell), nil
}

func (v *VM) bindGlobal(f *frame, name string, x runtime.Value, flags int32) {
	readonly := flags&bytecode.NewGlobalReadOnly != 0
	fresh := &runtime.Cell{Elem: valueCopy(x), ReadOnly: readonly}
	// a goroutine the initializer started may register the storage
	// meanwhile (see preinitGlobal)
	if old := f.fn.Pkg.Globals.SetNew(name, fresh); old != runtime.Value(fresh) {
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
		f.fn.Pkg.Globals.Set(name, fresh)
	}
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
	// ensureReady waits for another goroutine's in-progress
	// initialization; code of the initializer itself returns
	// without re-entering, and the storage is preinitialized below.
	if p := f.fn.Pkg; p != nil && p.Index != nil && !p.LazyInit {
		if d, ok := runtime.ConcreteIndex(p.Index).Lookup(name); ok && d.Kind == index.VarDecl {
			if err := v.ensureReadyFor(p, true); err != nil {
				f.trapErr(err)
			}
			if old, ok := p.Globals.Get(name); ok {
				if c, isCell := old.(*runtime.Cell); isCell {
					return c, true
				}
			}
			if p.State() == runtime.Initializing {
				if c := v.preinitGlobal(p, d); c != nil {
					return c, true
				}
			}
		}
	}
	if pkg := f.fn.Pkg; pkg != nil {
		if pkg.Index != nil {
			if _, own := runtime.ConcreteIndex(pkg.Index).Lookup(name); own {
				return nil, false
			}
		}
		p, err := v.dotImported(f, name)
		if err != nil {
			f.trapErr(err)
		}
		if p != nil {
			c, err := v.packageCell(p, name)
			if err != nil {
				f.trapErr(err)
			}
			return c, c != nil
		}
	}
	return nil, false
}

// preinitGlobal materializes the storage of a package-level variable first
// observed while its package is still initializing. Go allocates
// package-variable storage before initialization order runs; minigo keeps
// initialization lazy, so the cell appears here at the first operation that
// can observe the storage or its identity. The variable's initializer reuses
// the cell (see OpNewGlobal), preserving any published address. The result
// is nil when the name got bound to something else than a cell meanwhile.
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
	// Several goroutines of the initializer can get here for one variable:
	// all of them must see the same storage.
	c, _ := p.Globals.SetNew(d.Name, cell).(*runtime.Cell)
	return c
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
