package runtime

import "github.com/podhmo/minigo/internal/namesuggest"

// UndefinedError marks a resolution failure as [TrapCodeUndefined] when
// it becomes a trap. It keeps that classification across `%w` wrapping.
// Candidates carries close spellings collected after the failed lookup;
// Reason stays the bare undefined-name message while Error renders the
// human-facing hint.
type UndefinedError struct {
	Reason     string
	Candidates []string
}

func (e *UndefinedError) Error() string { return e.Reason + namesuggest.Suffix(e.Candidates) }

// memberNameCandidates collects close package-member spellings after a
// lookup has already failed. Index reads are declaration metadata only:
// collecting these names does not initialize the package or materialize
// any member. Visibility is caller-dependent — host lookups and go:linkname
// can use unexported members — so the script member path filters the result.
func (p *Package) memberNameCandidates(missing string) []string {
	var c namesuggest.Collector
	if p.Globals != nil {
		c.AddAll(p.Globals.Names())
	}
	if ix := ConcreteIndex(p.Index); ix != nil {
		namesuggest.AddKeys(&c, ix.Funcs)
		namesuggest.AddKeys(&c, ix.Types)
		namesuggest.AddKeys(&c, ix.Consts)
		namesuggest.AddKeys(&c, ix.Vars)
	}
	return c.Candidates(missing, 0)
}
