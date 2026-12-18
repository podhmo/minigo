package minigo

import (
	"context"
	"fmt"
	"go/token"

	internalvet "github.com/podhmo/minigo/internal/vet"
)

// VetKind names the check a [VetResult] came from: [VetKindStubCall]
// fails the run, [VetKindHint] is advisory only.
type VetKind string

const (
	VetKindStubCall VetKind = "stub-call"
	VetKindHint     VetKind = "hint"
)

// VetResult is one [Engine.Vet] finding.
type VetResult struct {
	Kind     VetKind
	Pos      token.Position
	Call     string // "pkg.Sym" as written (alias.Sym form)
	Resolved string // canonical "import/path.Sym" it resolves to
}

// IsHint reports whether this finding is advisory-only (a [VetKindHint]).
func (r VetResult) IsHint() bool { return r.Kind == VetKindHint }

func (r VetResult) String() string {
	if r.Kind == VetKindHint {
		return fmt.Sprintf("%s: hint: %s", r.Pos, r.Resolved)
	}
	return fmt.Sprintf("%s: call %s resolves to unregistered stub member %s", r.Pos, r.Call, r.Resolved)
}

// Vet loads ref without initializing it and reports calls that would
// fail at run time because nothing handles them (internal/vet).
func (e *Engine) Vet(ctx context.Context, ref string) ([]VetResult, error) {
	p, err := e.Package(ctx, ref)
	if err != nil {
		return nil, err
	}
	findings, err := internalvet.Scan(ctx, p, internalvet.Deps{
		Package:    e.Package,
		Position:   e.fset.Position,
		Registered: e.registeredVetSymbol,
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
		}
	}
	return out, nil
}
