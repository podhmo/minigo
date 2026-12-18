package compile

import (
	"fmt"
	"go/token"

	"github.com/podhmo/minigo/internal/namesuggest"
	"github.com/podhmo/minigo/internal/runtime"
)

// trapUndefinedTypeMember emits the missing package-qualified type trap
// with close type-name spellings when the index already proves the member
// absent.
func (c *compiler) trapUndefinedTypeMember(pos token.Pos, qualifier, member string, p *runtime.Package) {
	reason := fmt.Sprintf("undefined: %s.%s", qualifier, member)
	reason += namesuggest.Suffix(typeMemberNameCandidates(p, member))
	c.trapCode(pos, runtime.TrapCodeUndefined, "%s", reason)
}

// typeMemberNameCandidates collects type-only close spellings for a
// package-qualified type lookup. Like selMember it reads only indexed
// declaration metadata and already-bound globals, never initializers.
func typeMemberNameCandidates(p *runtime.Package, missing string) []string {
	var c namesuggest.Collector
	if p == nil {
		return nil
	}
	if p.Index != nil {
		namesuggest.AddKeysWhere(&c, runtime.ConcreteIndex(p.Index).Types, token.IsExported)
	}
	if p.Globals != nil {
		for _, name := range p.Globals.Names() {
			if !token.IsExported(name) {
				continue
			}
			if v, ok := p.Globals.Get(name); ok {
				if _, isType := v.(*runtime.TypeDef); isType {
					c.Add(name)
				}
			}
		}
	}
	return c.Candidates(missing, 0)
}
