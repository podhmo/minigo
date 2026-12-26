package minigo

import (
	"context"
	"fmt"
	"go/token"

	"github.com/podhmo/minigo/internal/runtime"
	internalvet "github.com/podhmo/minigo/internal/vet"
)

// VetKind names the check a [VetResult] came from: [VetKindStubCall]
// and [VetKindUndefined] fail the run, [VetKindHint] is advisory only.
type VetKind string

const (
	VetKindStubCall VetKind = "stub-call"
	// VetKindUndefined is a name that nothing declares, or a member that
	// its package does not have or the host does not bind.
	VetKindUndefined VetKind = "undefined"
	VetKindHint      VetKind = "hint"
)

// VetResult is one [Engine.Vet] finding.
type VetResult struct {
	Kind     VetKind
	Pos      token.Position
	Call     string // "pkg.Sym" as written (alias.Sym form), or a plain name
	Resolved string // canonical "import/path.Sym" it resolves to

	reason internalvet.Reason
}

// IsHint reports whether this finding is advisory-only (a [VetKindHint]).
func (r VetResult) IsHint() bool { return r.Kind == VetKindHint }

func (r VetResult) String() string {
	if r.Kind == VetKindHint {
		return fmt.Sprintf("%s: hint: %s", r.Pos, r.Resolved)
	}
	if r.Kind == VetKindUndefined {
		switch r.reason {
		case internalvet.ReasonUnexported:
			return fmt.Sprintf("%s: cannot refer to unexported name %s", r.Pos, r.Call)
		case internalvet.ReasonUnbound:
			return fmt.Sprintf("%s: %s exists in Go but is not bound to the host (see minigo help discovery)", r.Pos, r.Call)
		}
		return fmt.Sprintf("%s: undefined: %s", r.Pos, r.Call)
	}
	return fmt.Sprintf("%s: call %s resolves to unregistered stub member %s", r.Pos, r.Call, r.Resolved)
}

// Vet loads ref without initializing it and reports calls that would
// fail at run time because nothing handles them, and names that would not
// resolve. It reads the packages that ref imports, but not theirs, and says
// nothing about a member of a package it cannot find. Types are not checked.
func (e *Engine) Vet(ctx context.Context, ref string) ([]VetResult, error) {
	p, err := e.Package(ctx, ref)
	if err != nil {
		return nil, err
	}
	findings, err := internalvet.Scan(ctx, p, internalvet.Deps{
		Package:    e.Package,
		Position:   e.fset.Position,
		Registered: e.registeredVetSymbol,
		Special: func(path, name string) bool {
			e.mu.Lock()
			defer e.mu.Unlock()
			return e.specials.Has(runtime.SymbolID{PackagePath: path, Name: name})
		},
		Bound: func(path string) ([]string, bool) {
			if e.pkgModes[path] == ModeSource {
				return nil, false // a run reads the source instead
			}
			return e.BoundSymbols(path)
		},
		Source: e.SourceOf,
		Builtin: func(name string) bool {
			_, ok := e.builtins.Peek(name)
			return ok
		},
	})
	if err != nil {
		return nil, err
	}
	out := make([]VetResult, len(findings))
	for i, r := range findings {
		out[i] = VetResult{
			Kind:     VetKind(r.Kind),
			Pos:      r.Pos,
			Call:     r.Call,
			Resolved: r.Resolved,
			reason:   r.Reason,
		}
	}
	return out, nil
}
