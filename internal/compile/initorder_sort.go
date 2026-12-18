package compile

import (
	"go/ast"

	"github.com/podhmo/minigo/internal/index"
)

// sortInitSpecs returns dependency-gated priority order, matching go's types2 initOrder:
// repeatedly emit the unemitted spec with the fewest outstanding
// dependencies, breaking ties by declaration order. Dependencies
// only hold their dependants back — they are not pulled early — so
// a no-dep var declared between a dependant and its dep runs first
// ($GOROOT/test/fixedbugs/issue22326.go prints "abc_d": a, b, c in
// declaration order, then the dep-blocked `_ = f("_", c, b)`, then d).
func sortInitSpecs(ix *index.Index, reps []*index.Decl, deps map[*ast.ValueSpec]map[*ast.ValueSpec]bool) []*index.Decl {
	bySpec := map[*ast.ValueSpec]*index.Decl{}
	order := map[*ast.ValueSpec]int{}
	for i, d := range reps {
		vs := d.Spec.(*ast.ValueSpec)
		bySpec[vs] = d
		order[vs] = i
	}
	ndeps := map[*ast.ValueSpec]int{}
	consumers := map[*ast.ValueSpec][]*ast.ValueSpec{}
	for _, d := range reps {
		vs := d.Spec.(*ast.ValueSpec)
		ndeps[vs] = len(deps[vs])
		for dep := range deps[vs] {
			if _, ok := bySpec[dep]; ok {
				consumers[dep] = append(consumers[dep], vs)
			}
		}
	}
	var out []*index.Decl
	emitted := map[*ast.ValueSpec]bool{}
	// Const specs pop before every var spec — go/types2's priority puts
	// constants first so a var's const dependency never holds it back
	// (issue66575). The tier only applies among ready nodes: a minigo
	// const still evaluates its expression at init, so a const blocked
	// on unemitted var deps (len(b.a)) can't pop until they exist.
	isConstSpec := func(vs *ast.ValueSpec) bool {
		for _, n := range vs.Names {
			if ix.Consts[n.Name] != nil {
				return true
			}
		}
		return false
	}
	for len(emitted) < len(reps) {
		var best *index.Decl
		bestDeps, bestOrder := -1, -1
		bestRank := 1
		for _, d := range reps {
			vs := d.Spec.(*ast.ValueSpec)
			if emitted[vs] {
				continue
			}
			rank := 1
			if isConstSpec(vs) && ndeps[vs] == 0 {
				rank = 0
			}
			if best == nil || rank < bestRank ||
				(rank == bestRank && (ndeps[vs] < bestDeps || (ndeps[vs] == bestDeps && order[vs] < bestOrder))) {
				best, bestDeps, bestOrder, bestRank = d, ndeps[vs], order[vs], rank
			}
		}
		// a dependency cycle leaves every node dep-blocked; the minimum
		// still pops, keeping the order total like go's cycle fallback.
		vs := best.Spec.(*ast.ValueSpec)
		emitted[vs] = true
		out = append(out, best)
		for _, consumer := range consumers[vs] {
			ndeps[consumer]--
		}
	}
	return out
}
