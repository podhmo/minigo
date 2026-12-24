package vm

import (
	"go/ast"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
)

// hostMethodSigMatch compares a signature-bearing requirement against
// the reflect method on a host box — reflect methods carry no declared
// signature for dynFns, so without this their name alone satisfied any
// same-named requirement regardless of signature. Non-host values and
// unspellable requirements keep the name-only pass.
func (v *VM) hostMethodSigMatch(reqFn *runtime.Function, m string, x runtime.Value) bool {
	u := x
	if d, ok := runtime.Deref(u); ok {
		u = d
	}
	gv, ok := runtime.Unwrap(u).(*runtime.GoValue)
	if !ok {
		return true
	}
	rv := hostbridge.RVOf(gv.V)
	if !rv.IsValid() {
		return true
	}
	hm := rv.MethodByName(m)
	if !hm.IsValid() {
		return true // the name pass already decided presence
	}
	sig, pkg, file, binds := runtime.FuncSigOf(reqFn)
	if sig == nil {
		return true
	}
	mt := hm.Type()
	from := &runtime.TypeDef{Pkg: pkg, File: file, Binds: binds}
	return v.funcTypeFitsHostSeen(from, sig, mt, hostSigSeen{})
}

// sigTypeFitsHost reports whether a signature position's declared type
// expr, resolved in its declaring context, matches the reflect type a
// host method carries. Spellings miss what resolution knows: an alias
// (`type S = string` spells S where the host spells string), and a
// facade's method results spell its concrete type where the interface
// names the public one (`Elem() reflect.Type` vs `Elem() *RType`).
// Unresolvable positions stay permissive — the name pass already
// decided presence.
func (v *VM) sigTypeFitsHostSeen(from *runtime.TypeDef, e ast.Expr, rt hostbridge.Type, seen hostSigSeen) bool {
	// Composite type exprs compare structurally: ResolveType peels a
	// `*` to the element's typedef, so `Equal(*T)` would look like
	// `Equal(T)` if the leaf typedef answered for the whole expr. The
	// structural walk only applies to unnamed host types — a named
	// host type (`net.IP` over []byte) is identical only to its own
	// spelling, so it falls through to the leaf compare.
	switch t := e.(type) {
	case *ast.ParenExpr:
		return v.sigTypeFitsHostSeen(from, t.X, rt, seen)
	}
	if rt.Name() != "" {
		switch e.(type) {
		case *ast.StarExpr, *ast.ArrayType, *ast.MapType, *ast.ChanType:
			// a composite spelling never names a named type —
			// `*string` is not `string` even though ResolveType
			// would peel the `*` and answer the element typedef.
			return false
		}
	} else {
		switch t := e.(type) {
		case *ast.StarExpr:
			return rt.Kind() == hostbridge.KindPointer && v.sigTypeFitsHostSeen(from, t.X, rt.Elem(), seen)
		case *ast.ArrayType:
			if t.Len == nil {
				return rt.Kind() == hostbridge.KindSlice && v.sigTypeFitsHostSeen(from, t.Elt, rt.Elem(), seen)
			}
			if rt.Kind() != hostbridge.KindArray {
				return false
			}
			// `[16]byte` never satisfies `[4]byte`: type identity
			// includes the constant length. A length still unfolded
			// keeps the element-only compare — the name pass already
			// decided presence.
			if n, ok := runtime.FoldedArrayLen(from.Pkg, t); ok && int64(rt.Len()) != n {
				return false
			}
			return v.sigTypeFitsHostSeen(from, t.Elt, rt.Elem(), seen)
		case *ast.MapType:
			return rt.Kind() == hostbridge.KindMap &&
				v.sigTypeFitsHostSeen(from, t.Key, rt.Key(), seen) &&
				v.sigTypeFitsHostSeen(from, t.Value, rt.Elem(), seen)
		case *ast.ChanType:
			dir := hostbridge.KindBothDir
			if t.Dir == ast.SEND {
				dir = hostbridge.KindSendDir
			} else if t.Dir == ast.RECV {
				dir = hostbridge.KindRecvDir
			}
			return rt.Kind() == hostbridge.KindChan && rt.ChanDir() == dir &&
				v.sigTypeFitsHostSeen(from, t.Value, rt.Elem(), seen)
		case *ast.FuncType:
			return v.funcTypeFitsHostSeen(from, t, rt, seen)
		}
	}
	td, err := v.H.ResolveType(from, e)
	if err != nil || td == nil {
		// `any` is not in the basic-name table so the resolver may not
		// answer — but it is a real type for signature identity: the
		// host position must itself be the empty interface. A declared
		// `type any = T` resolves above and never reaches this.
		if id, ok := e.(*ast.Ident); ok && id.Name == "any" {
			return rt.Kind() == hostbridge.KindInterface && rt.NumMethod() == 0
		}
		return true
	}
	td = v.peelAlias(td)
	if rt.Kind() == hostbridge.KindFunc && td.Kind == runtime.KindFunc &&
		len(td.TParams) > 0 && len(td.Binds) > 0 && hostGenericOriginMatch(rt, td) {
		// A generic defined func type (iter.Seq[T]) keeps its instantiated
		// origin in reflect's name but its value kind is func. Exact
		// instantiation names carry the type arguments; when they cannot be
		// spelled, fall back to the specialized underlying signature only
		// when every argument occurs in it. Recursive types coinduct on the
		// active typedef/host pair instead of unfolding forever.
		if ft, ok := runtime.TypeExpr(td).(*ast.FuncType); ok {
			instName, spellable := v.hostGenericInstName(rt, td)
			if spellable && rt.Name() != instName {
				return false
			}
			if !spellable && !genericFuncTypeArgsVisible(td, ft) {
				return false
			}
			pair := hostCoindPair(runtime.DisplayName(td), td.Pkg, rt)
			return hostCoinduct(seen, pair, spellable, func() bool {
				return v.funcTypeFitsHostSeen(td, ft, rt, seen)
			})
		}
	}
	if td.HostNew != nil {
		ht := runtime.HostType(td)
		if rt == ht || rt.AssignableTo(ht) {
			return true
		}
		// a facade boxes its zero as *T, but a signature position can
		// legitimately carry T itself — e.g. the element of a declared
		// *T after the composite walk peeled the star.
		return ht.Kind() == hostbridge.KindPointer && rt == ht.Elem()
	}
	if td.Kind == runtime.KindInterface {
		// Interface comparison recurses through method signatures; a
		// type mentioning itself through them (a host interface whose
		// methods return it, a generic func type folding back through
		// an anonymous interface) revisits the same pair — coinduct on
		// it instead of unfolding forever.
		pair := hostCoindPair(runtime.TypSpelling(e, from), td.Pkg, rt)
		return hostCoinduct(seen, pair, true, func() bool {
			return v.hostIfaceReqsCover(td, rt, seen)
		})
	}
	return rt.String() == runtime.TypGoSpelling(e, from) ||
		(td.Name != "" && rt.String() == td.Name)
}

// hostCoindPair keys an active source/host comparison: the package path
// qualifies the source spelling so same-named types from different
// packages stay distinct.
func hostCoindPair(source string, pkg *runtime.Package, rt hostbridge.Type) hostSigPair {
	if pkg != nil {
		source = pkg.Path + "\x00" + source
	}
	return hostSigPair{source: source, host: rt}
}

// hostCoinduct runs body under the active-pair guard: a repeated pair
// means the comparison loops back on itself through method or signature
// recursion. repeat is the answer for that loop — true for ordinary
// coinductive type recursion, but false when a generic instantiation's
// type arguments could not be verified exactly: returning to the same pair
// is not evidence that those arguments agree.
func hostCoinduct(seen hostSigSeen, pair hostSigPair, repeat bool, body func() bool) bool {
	if answer, ok := seen[pair]; ok {
		return answer
	}
	seen[pair] = repeat
	fits := body()
	delete(seen, pair)
	return fits
}
