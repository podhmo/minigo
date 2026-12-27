package minigo

import (
	"context"
	"fmt"
	"go/ast"
	"reflect"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
	"github.com/podhmo/minigo/internal/typedef"
)

// ReplaceSourceFunc replaces a package-level source function before the
// package initializes. ref is the source package reference Engine.Package
// accepts and name is a non-generic function declared there. replacement
// may be a package-level script function value (for example one read with
// [Engine.Member]) with the same signature, a Go func, or a
// *runtime.BuiltinFunc with a Go Target. Script closures and local function
// values are rejected because captured state cannot be re-materialized. Go
// functions use the source-call result convention: a trailing error remains a script result value.
// For a Go replacement, predeclared basic parameter and result types must match exactly; every source type outside that set is any.
// Values crossing that any use pass-through marshaling: predeclared scalar values use their Go counterparts and other script values stay opaque, so returning one preserves the script value.
// Register replacements before running or otherwise materializing the
// package. Direct calls, package-qualified calls and function values read
// the replacement. Method dispatch and calls through already-compiled host
// code are outside this mechanism, and replacements do not rewrite imports
// of a host-bound package. A stale inherited replacement does not stop a
// later session from loading; calling it reports the validation error until
// it is registered again.
func (e *Engine) ReplaceSourceFunc(ctx context.Context, ref, name string, replacement any) error {
	if name == "" {
		return fmt.Errorf("ReplaceSourceFunc: empty function name")
	}
	pkg, err := e.Package(ctx, ref)
	if err != nil {
		return err
	}
	if pkg.Index == nil {
		return fmt.Errorf("ReplaceSourceFunc %s.%s: %s is not a source package", pkg.Path, name, pkg.Path)
	}
	if st := pkg.State(); st != runtime.Parsed && st != runtime.Indexed {
		return fmt.Errorf("ReplaceSourceFunc %s.%s: package is already initializing", pkg.Path, name)
	}
	v, err := e.sourceReplacementValue(pkg, name, replacement)
	if err != nil {
		return err
	}
	provenance, err := sourceReplacementProvenanceOf(v)
	if err != nil {
		return fmt.Errorf("ReplaceSourceFunc %s.%s: %w", pkg.Path, name, err)
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	reps := e.srcReplacements[pkg.Path]
	_, replacing := reps[name]
	if !replacing {
		if _, ok := pkg.Globals.Get(name); ok {
			return fmt.Errorf("ReplaceSourceFunc %s.%s: function is already materialized", pkg.Path, name)
		}
	}
	if reps == nil {
		reps = map[string]sourceReplacement{}
		e.srcReplacements[pkg.Path] = reps
	}
	reps[name] = sourceReplacement{value: v, provenance: provenance}
	pkg.Globals.Set(name, sourceReplacementInitWrapper(pkg, name, v))
	return nil
}

// sourceReplacementValue validates replacement against the source function
// declaration and normalizes plain Go funcs into script-callable builtins.
func (e *Engine) sourceReplacementValue(pkg *runtime.Package, name string, replacement any) (runtime.Value, error) {
	d, ok := runtime.ConcreteIndex(pkg.Index).Funcs[name]
	if !ok || d.Kind != index.FuncDecl || d.Func == nil || d.Func.Type == nil {
		return nil, fmt.Errorf("ReplaceSourceFunc %s.%s: no source function with that name", pkg.Path, name)
	}
	if d.Func.Type.TypeParams != nil && len(d.Func.Type.TypeParams.List) != 0 {
		return nil, fmt.Errorf("ReplaceSourceFunc %s.%s: generic source functions are not supported", pkg.Path, name)
	}
	v := runtime.Unwrap(replacement)
	if fn := replacementFunc(v); fn != nil {
		if len(fn.TParams) != 0 {
			return nil, fmt.Errorf("ReplaceSourceFunc %s.%s: generic replacement functions are not supported", pkg.Path, name)
		}
		req := &runtime.Function{Pkg: pkg, File: d.File, Decl: d.Func, Name: name}
		if !runtime.SigIdentical(req, fn, sourceTypeResolver{e.td}) {
			return nil, fmt.Errorf("ReplaceSourceFunc %s.%s: replacement signature does not match the source function", pkg.Path, name)
		}
		return v, nil
	}

	target := replacement
	if bf, ok := v.(*runtime.BuiltinFunc); ok {
		target = bf.Target
	}
	rt := reflect.TypeOf(target)
	if rt == nil || rt.Kind() != reflect.Func {
		return nil, fmt.Errorf("ReplaceSourceFunc %s.%s: replacement must be a script or Go function, got %T", pkg.Path, name, replacement)
	}
	want := hostbridge.SigHostType(d.Func.Type)
	if rt != want {
		return nil, fmt.Errorf("ReplaceSourceFunc %s.%s: Go replacement type %s does not match source-compatible type %s", pkg.Path, name, rt, want)
	}
	if bf, ok := v.(*runtime.BuiltinFunc); ok && !bf.WrapsTarget && bf.Fn != nil {
		return v, nil
	}
	// A generic WrapFunc adapter uses host-call error semantics; rewrap its
	// target so a trailing error remains the source function's result value.
	return stdlib.WrapPassThroughBind(pkg.Path+"."+name, target), nil
}

// sourceTypeResolver adapts the typedef resolver to runtime.TypeResolver;
// its interface-signature hook has the typedef package's more specific name.
type sourceTypeResolver struct{ td *typedef.Resolver }

func (r sourceTypeResolver) PeelAlias(td *runtime.TypeDef) *runtime.TypeDef {
	return r.td.PeelAliasTd(td)
}
func (r sourceTypeResolver) IfaceReqs(td *runtime.TypeDef) (map[string]bool, error) {
	return r.td.IfaceReqs(td)
}
func (r sourceTypeResolver) IfaceSigs(td *runtime.TypeDef) (map[string]*runtime.Function, error) {
	return r.td.IfaceSigReqs(td)
}
func (r sourceTypeResolver) ResolveType(td *runtime.TypeDef, x ast.Expr) (*runtime.TypeDef, error) {
	return r.td.ResolveTypeRef(td, x)
}
func (r sourceTypeResolver) ElemOf(td *runtime.TypeDef) (*runtime.TypeDef, error) {
	return r.td.ElemOf(td)
}
func (r sourceTypeResolver) Underlying(td *runtime.TypeDef) *runtime.TypeDef {
	u, err := r.td.Underlying(td)
	if err != nil || u == nil {
		return td
	}
	return u
}

func replacementFunc(v runtime.Value) *runtime.Function {
	switch x := v.(type) {
	case *runtime.Function:
		return x
	case *runtime.Closure:
		return x.Fn
	default:
		return nil
	}
}

// sourceReplacementInitWrapper restores the initialization guarantee around
// a pre-seeded replacement. The replacement sits in Globals before the
// package initializes, so member lookup would otherwise return it through
// the lazy early path. The first call completes the target package's
// initialization on the calling VM, initializes a script replacement's own
// package, then forwards to the replacement. EnsureReadyIn is scope-aware:
// a call reached from the package's own initializer proceeds instead
// of deadlocking initOnce.
func sourceReplacementInitWrapper(p *runtime.Package, name string, replacement runtime.Value) runtime.Value {
	return &runtime.BuiltinFunc{
		Name:     p.Path + "." + name,
		Forwards: true,
		Fn: func(vm runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			scope := runtime.InitScopeOf(vm)
			runInit := func(fn *runtime.Function) error {
				_, err := vm.Call(fn, nil)
				return err
			}
			if p.Index != nil && !p.LazyInit {
				if err := runtime.EnsureReadyIn(p, scope, runInit); err != nil {
					return nil, err
				}
			}
			if fn := replacementFunc(replacement); fn != nil && fn.Pkg != nil && fn.Pkg != p && fn.Pkg.Index != nil && !fn.Pkg.LazyInit {
				if err := runtime.EnsureReadyIn(fn.Pkg, scope, runInit); err != nil {
					return nil, err
				}
			}
			return vm.Call(replacement, args)
		},
	}
}

// sourceReplacement is the session-registry form of one replacement. A
// package-level script function is re-materialized from its provenance in
// every forked session so its package globals belong to that session.
type sourceReplacement struct {
	value      runtime.Value
	provenance *sourceReplacementProvenance
	err        error
}

type sourceReplacementProvenance struct {
	pkgPath string
	name    string
}

type sourceReplacementReload struct {
	targetPath string
	targetName string
	provenance *sourceReplacementProvenance
}

func sourceReplacementProvenanceOf(v runtime.Value) (*sourceReplacementProvenance, error) {
	switch x := runtime.Unwrap(v).(type) {
	case *runtime.Function:
		return packageFuncProvenance(x)
	case *runtime.Closure:
		if len(x.Upvals) != 0 {
			return nil, fmt.Errorf("script replacement closures with captured variables are not supported")
		}
		return packageFuncProvenance(x.Fn)
	default:
		return nil, nil
	}
}

func packageFuncProvenance(fn *runtime.Function) (*sourceReplacementProvenance, error) {
	if fn == nil || fn.Pkg == nil || fn.Pkg.Index == nil || fn.Name == "" || fn.Recv != "" || len(fn.Binds) != 0 || len(fn.OuterTParams) != 0 {
		return nil, fmt.Errorf("script replacement must be a package-level source function")
	}
	d, ok := runtime.ConcreteIndex(fn.Pkg.Index).Funcs[fn.Name]
	if !ok || d.Kind != index.FuncDecl || d.Func != fn.Decl {
		return nil, fmt.Errorf("script replacement must be a package-level source function")
	}
	return &sourceReplacementProvenance{pkgPath: fn.Pkg.Path, name: fn.Name}, nil
}

// copySourceReplacementsLocked copies the registry while e.mu is held.
// Script entries are copied without their parent's value; the caller
// reloads them after releasing the lock.
func (e *Engine) copySourceReplacementsLocked(s *Engine) []sourceReplacementReload {
	var reloads []sourceReplacementReload
	for path, reps := range e.srcReplacements {
		cp := make(map[string]sourceReplacement, len(reps))
		for name, rep := range reps {
			if rep.provenance != nil {
				reloads = append(reloads, sourceReplacementReload{targetPath: path, targetName: name, provenance: rep.provenance})
				rep.value = nil
				rep.err = nil
			}
			cp[name] = rep
		}
		s.srcReplacements[path] = cp
	}
	return reloads
}

func (e *Engine) reloadSourceReplacements(reloads []sourceReplacementReload) {
	for _, r := range reloads {
		e.reloadSourceReplacement(r)
	}
}

func (e *Engine) reloadSourceReplacement(r sourceReplacementReload) {
	rep := sourceReplacement{provenance: r.provenance}
	pkg, err := e.loadPath(context.Background(), r.provenance.pkgPath)
	if err == nil {
		d, ok := runtime.ConcreteIndex(pkg.Index).Funcs[r.provenance.name]
		if !ok {
			err = fmt.Errorf("no source function %s", r.provenance.name)
		} else {
			rep.value, err = e.materialize(pkg, d)
		}
	}
	if err == nil {
		prov, perr := sourceReplacementProvenanceOf(rep.value)
		if perr != nil {
			err = perr
		} else if prov == nil || *prov != *r.provenance {
			err = fmt.Errorf("replacement did not reload as a package-level source function")
		}
	}
	if err == nil {
		var target *runtime.Package
		target, err = e.loadPath(context.Background(), r.targetPath)
		if err == nil {
			if err = e.seedSourceReplacement(target, r.targetName, rep.value); err != nil {
				seedInvalidSourceReplacement(target, r.targetName, err)
			}
		}
	}
	if err != nil {
		rep.err = fmt.Errorf("reload replacement %s.%s: %w", r.provenance.pkgPath, r.provenance.name, err)
		// A same-package provenance load already passed installSourceReplacements.
		if r.provenance.pkgPath == r.targetPath && pkg != nil {
			seedInvalidSourceReplacement(pkg, r.targetName, rep.err)
		}
	}

	e.mu.Lock()
	if reps := e.srcReplacements[r.targetPath]; reps != nil {
		if cur, ok := reps[r.targetName]; ok {
			cur.value = rep.value
			cur.err = rep.err
			reps[r.targetName] = cur
		}
	}
	e.mu.Unlock()
}

func (e *Engine) seedSourceReplacement(p *runtime.Package, name string, value runtime.Value) error {
	if _, err := e.sourceReplacementValue(p, name, value); err != nil {
		return err
	}
	p.Globals.Set(name, sourceReplacementInitWrapper(p, name, value))
	return nil
}

func seedInvalidSourceReplacement(p *runtime.Package, name string, cause error) {
	invalid := &runtime.BuiltinFunc{
		Name: p.Path + "." + name,
		Fn: func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
			return nil, fmt.Errorf("stale source replacement %s.%s: %w", p.Path, name, cause)
		},
	}
	p.Globals.Set(name, sourceReplacementInitWrapper(p, name, invalid))
}

// installSourceReplacements seeds registered replacements before indexing
// completes. Revalidating here catches source edits between registration
// and a later session's first load of the same package. A stale replacement
// must not fail the load itself: the session needs the package object so
// ReplaceSourceFunc can register a refreshed replacement, so the stale entry
// becomes a callable error instead.
func (e *Engine) installSourceReplacements(p *runtime.Package) {
	e.mu.Lock()
	reps := make(map[string]sourceReplacement, len(e.srcReplacements[p.Path]))
	for name, rep := range e.srcReplacements[p.Path] {
		reps[name] = rep
	}
	e.mu.Unlock()
	for name, rep := range reps {
		if rep.err != nil {
			seedInvalidSourceReplacement(p, name, rep.err)
			continue
		}
		if rep.value == nil {
			continue
		}
		if err := e.seedSourceReplacement(p, name, rep.value); err != nil {
			seedInvalidSourceReplacement(p, name, err)
		}
	}
}
