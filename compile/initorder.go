package compile

import (
	"go/ast"

	"github.com/podhmo/minigo/index"
	"github.com/podhmo/minigo/runtime"
)

// orderSpecs sorts var/const specs in dependency order (Go spec: package-level
// initialization proceeds in dependency order, with source order as the
// tie-breaker). A spec depends on every package-level name free in its value
// expressions — including names reached transitively through function bodies
// (`var x = f()` depends on every package-level var f reads, and on what
// functions f calls read, recursively). Cyclic leftovers keep source order.
func orderSpecs(ix *index.Index, reps []*index.Decl) []*index.Decl {
	declared := map[string]bool{}
	for n := range ix.Vars {
		declared[n] = true
	}
	for n := range ix.Consts {
		declared[n] = true
	}

	// a method name stands for one declaring type's method (the first
	// the type map yields, as the per-name scan did)
	methods := map[string]*index.Decl{}
	for _, td := range ix.Types {
		for name, m := range td.Methods {
			if m != nil && methods[name] == nil {
				methods[name] = m
			}
		}
	}

	// package-level names referenced by an AST (also covers nested func
	// literals). Locals, fields and builtins never feed a dependency, so
	// they stay out of the sets funcRefs merges transitively. Type
	// positions are not value references either: without that distinction
	// `new(term)` can chase a method named term, and keyed struct literal
	// fields can invent dependencies on same-named package vars.
	var typeExprName func(ast.Expr, int) bool
	typeExprName = func(e ast.Expr, depth int) bool {
		if depth > 16 || e == nil {
			return false
		}
		switch x := ast.Unparen(e).(type) {
		case *ast.Ident:
			if ix.Types[x.Name] != nil || runtime.BasicTypedef(x.Name) != nil {
				return true
			}
		case *ast.IndexExpr:
			return typeExprName(x.X, depth+1)
		case *ast.IndexListExpr:
			return typeExprName(x.X, depth+1)
		}
		return false
	}
	var literalKeysAreValues func(ast.Expr, int) bool
	literalKeysAreValues = func(e ast.Expr, depth int) bool {
		if depth > 16 {
			return false
		}
		if e == nil {
			return true
		}
		switch x := ast.Unparen(e).(type) {
		case *ast.MapType, *ast.ArrayType:
			return true
		case *ast.StructType:
			return false
		case *ast.Ident:
			if td := ix.Types[x.Name]; td != nil && td.Decl != nil {
				if ts, ok := td.Decl.Spec.(*ast.TypeSpec); ok {
					return literalKeysAreValues(ts.Type, depth+1)
				}
			}
		}
		// An imported or otherwise unresolved composite type may be a map:
		// over-approximating the key as a value keeps a real dependency,
		// while resolved local structs still drop their field names.
		return true
	}
	var walkRefs func(ast.Node, map[string]bool)
	walkRefs = func(n ast.Node, out map[string]bool) {
		ast.Inspect(n, func(x ast.Node) bool {
			switch x := x.(type) {
			case *ast.CompositeLit:
				keysAreValues := literalKeysAreValues(x.Type, 0)
				for _, elt := range x.Elts {
					if kv, ok := elt.(*ast.KeyValueExpr); ok && !keysAreValues {
						walkRefs(kv.Value, out)
					} else {
						walkRefs(elt, out)
					}
				}
				return false
			case *ast.CallExpr:
				fun := ast.Unparen(x.Fun)
				if id, ok := fun.(*ast.Ident); ok && (id.Name == "new" || id.Name == "make") {
					if _, shadowed := ix.Lookup(id.Name); !shadowed {
						if len(x.Args) > 1 {
							for _, arg := range x.Args[1:] {
								walkRefs(arg, out)
							}
						}
						return false
					}
				}
				if !typeExprName(fun, 0) {
					walkRefs(x.Fun, out)
				}
				for _, arg := range x.Args {
					walkRefs(arg, out)
				}
				return false
			case *ast.Ident:
				if declared[x.Name] || ix.Funcs[x.Name] != nil || methods[x.Name] != nil {
					out[x.Name] = true
				}
			}
			return true
		})
	}
	refs := func(n ast.Node, out map[string]bool) {
		walkRefs(n, out)
	}

	// funcRefs(name) = package-level names reachable from the function's
	// body, transitively through other functions/methods it references.
	funcRefsCache := map[string]map[string]bool{}
	var funcRefs func(name string, depth int) map[string]bool
	funcRefs = func(name string, depth int) map[string]bool {
		if depth > 16 {
			return nil // recursion budget: cycles/deep chains keep source order
		}
		if r, ok := funcRefsCache[name]; ok {
			return r
		}
		d := ix.Funcs[name]
		if d == nil {
			d = methods[name]
		}
		if d == nil {
			funcRefsCache[name] = nil
			return nil
		}
		r := map[string]bool{}
		refs(d.Func, r)
		// follow function-valued references one level further
		for n := range r {
			if declared[n] {
				continue
			}
			for m := range funcRefs(n, depth+1) {
				r[m] = true
			}
		}
		funcRefsCache[name] = r
		return r
	}

	// spec -> specs it depends on (a spec provides its names)
	providedBy := map[string]*ast.ValueSpec{}
	for _, d := range reps {
		vs := d.Spec.(*ast.ValueSpec)
		for _, n := range vs.Names {
			providedBy[n.Name] = vs
		}
	}

	deps := map[*ast.ValueSpec]map[*ast.ValueSpec]bool{}
	for _, d := range reps {
		vs := d.Spec.(*ast.ValueSpec)
		vals := vs.Values
		if len(vals) == 0 {
			vals = d.Inherited
		}
		ds := map[*ast.ValueSpec]bool{}
		names := map[string]bool{}
		for _, e := range vals {
			refs(e, names)
		}
		// widen direct references through function bodies
		for n := range names {
			if declared[n] {
				continue
			}
			for m := range funcRefs(n, 0) {
				names[m] = true
			}
		}
		for n := range names {
			if !declared[n] {
				continue
			}
			if dep := providedBy[n]; dep != nil && dep != vs {
				ds[dep] = true
			}
		}
		deps[vs] = ds
	}

	// dependency-gated priority order, matching go's types2 initOrder:
	// repeatedly emit the unemitted spec with the fewest outstanding
	// dependencies, breaking ties by declaration order. Dependencies
	// only hold their dependants back — they are not pulled early — so
	// a no-dep var declared between a dependant and its dep runs first
	// ($GOROOT/test/fixedbugs/issue22326.go prints "abc_d": a, b, c in
	// declaration order, then the dep-blocked `_ = f("_", c, b)`, then d).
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
