package minigo

import (
	"context"
	"fmt"

	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
)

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
