package vm

import (
	"fmt"
	"go/token"
	"strings"

	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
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
		site.Cache.Store(&globalSlot{env: env, gen: gen, cell: cell, val: val})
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
	if file != nil {
		var imported *runtime.Package
		for _, ref := range pkg.Imports[file] {
			if ref.Alias != "." {
				continue
			}
			if !token.IsExported(name) && !ref.AllNames {
				continue
			}
			p, err := runtime.MaterializeImport(ref)
			if err != nil {
				return nil, nil, false, fmt.Errorf("dot import %s: %s", ref.Path, err)
			}
			_, inGlobals := p.Globals.Get(name)
			inIndex := false
			if p.Index != nil {
				_, inIndex = runtime.ConcreteIndex(p.Index).Lookup(name)
			}
			if !inGlobals && !inIndex {
				continue
			}
			if imported != nil {
				return nil, nil, false, fmt.Errorf("ambiguous dot-imported name: %s", name)
			}
			imported = p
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
				imported.Globals.Set(name, mv) // see selectMember's ImportRef case
			}
			return mv, nil, false, nil
		}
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

// importGlobalCell resolves &pkg.name to the package global's storage
// cell, or nil when the member is not a cell-backed variable (a host
// binding), leaving the caller's generic ref path in charge.
func (v *VM) importGlobalCell(f *frame, b *runtime.ImportRef, name string) *runtime.Cell {
	if !token.IsExported(name) && !b.AllNames {
		f.trap("cannot refer to unexported name %s.%s", b.Path, name)
	}
	p, err := runtime.MaterializeImport(b)
	if err != nil {
		f.trap("import %s: %s", b.Path, err)
	}
	mv, err := v.memberOf(p, name)
	if err != nil {
		f.trapErr(filterUndefinedCandidates(err, !b.AllNames))
	}
	c, _ := mv.(*runtime.Cell)
	return c
}
