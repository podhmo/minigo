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
// package, then forwards to the replacement. EnsureReadyRun is owner-aware:
// a call reached from an initializer on the same goroutine proceeds instead
// of deadlocking initOnce.
func sourceReplacementInitWrapper(p *runtime.Package, name string, replacement runtime.Value) runtime.Value {
	return &runtime.BuiltinFunc{
		Name:     p.Path + "." + name,
		Forwards: true,
		Fn: func(vm runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			runInit := func(fn *runtime.Function) error {
				_, err := vm.Call(fn, nil)
				return err
			}
			if p.Index != nil && !p.LazyInit {
				if err := runtime.EnsureReadyRun(p, runInit); err != nil {
					return nil, err
				}
			}
			if fn := replacementFunc(replacement); fn != nil && fn.Pkg != nil && fn.Pkg != p && fn.Pkg.Index != nil && !fn.Pkg.LazyInit {
				if err := runtime.EnsureReadyRun(fn.Pkg, runInit); err != nil {
					return nil, err
				}
			}
			return vm.Call(replacement, args)
		},
	}
}
