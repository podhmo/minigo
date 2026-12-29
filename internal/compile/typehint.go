// Package compile lowers Go functions, package initializers and
// expressions to [bytecode.Chunk] values for the minigo stack VM.
//
// Every Go program compiles. A construct outside the supported subset
// compiles to a [bytecode.OpTrap] that fails at run time, with its
// position, only if execution reaches it.
//
// Only locals and upvalues are resolved at compile time. Any other name
// compiles to [bytecode.OpGlobal] or [bytecode.OpSetGlobal] and is looked
// up at run time (file imports, then package globals, then builtins),
// which keeps imports lazy.
package compile

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"strconv"
	"strings"

	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/semantics"
	"github.com/podhmo/minigo/internal/source"
	"github.com/podhmo/minigo/internal/spike"
	"github.com/podhmo/minigo/syntax"
)

// noteDeclTyp records the statically-known type expression a var/param
// name was declared with (or inferrably bound to by `:=`), so the
// operand-assignability gate can compare named types at compile time.
func (s *fscope) noteDeclTyp(name string, te ast.Expr, file *syntax.File) {
	if len(s.blocks) == 0 || te == nil {
		return
	}
	if b := s.blocks[len(s.blocks)-1][name]; b != nil {
		b.declTyp = te
		b.declTypFile = file
	}
}

// noteDeferTyp records that a name's declared type is a deferred fact —
// the value expression to ask about at run time.
func (s *fscope) noteDeferTyp(name string, x ast.Expr) {
	if len(s.blocks) == 0 || x == nil {
		return
	}
	if b := s.blocks[len(s.blocks)-1][name]; b != nil {
		b.declDefer = x
	}
}

// isIfaceTypeExpr reports whether e syntactically names an interface
// type: `interface{...}`, `any`, `error`, a local `type I interface{}`
// decl, or a package typedef whose spec is an interface. Used to pick
// pair-strict equality for interface-typed switch tags.
func (c *compiler) isIfaceTypeExpr(e ast.Expr) bool {
	switch t := e.(type) {
	case *ast.InterfaceType:
		return true
	case *ast.ParenExpr:
		return c.isIfaceTypeExpr(t.X)
	case *ast.Ident:
		if t.NamePos == token.NoPos && predeclaredTypeNames[t.Name] {
			// synthesized name: the builtin, not the shadow
			return t.Name == "any" || t.Name == "error"
		}
		info, found := c.resolveName(t.Name)
		return found && info.iface
	}
	return false
}

// isIfaceExpr reports whether e statically yields an interface value:
// a conversion to an interface type (`any(x)`, `interface{}(x)`,
// `error(v)`) or a type assert to one (`v.(I)`).
func (c *compiler) isIfaceExpr(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return c.isIfaceExpr(x.X)
	case *ast.CallExpr:
		if len(x.Args) == 1 && c.isIfaceTypeExpr(x.Fun) {
			return true // a conversion to an interface type — any(x)
		}
		// a call whose declared result is interface-typed: `f() == x`
		// compares dynamically like `a == x` on `var a any`; reading it
		// as a plain binary op would reject differently-typed operands
		// where Go's interface equality answers.
		switch fn := x.Fun.(type) {
		case *ast.FuncLit:
			if rs := fn.Type.Results; rs != nil && len(rs.List) == 1 {
				return c.isIfaceTypeExpr(rs.List[0].Type)
			}
		case *ast.Ident:
			if c.fs.lookupBinding(fn.Name) == nil && c.pkg != nil && c.pkg.Index != nil {
				if fd := runtime.ConcreteIndex(c.pkg.Index).Funcs[fn.Name]; fd != nil && fd.Func != nil {
					if rs := fd.Func.Type.Results; rs != nil && len(rs.List) == 1 {
						// the declared-signature walk: a type-param
						// result is opaque, and the spelling's type
						// names resolve in the decl file's scope.
						return c.funcTypeResultOpTyp(fd.Func.Type, fd.File).iface
					}
				}
			}
		}
		return false
	case *ast.TypeAssertExpr:
		return x.Type != nil && c.isIfaceTypeExpr(x.Type)
	case *ast.Ident:
		if c.fs.isIfaceVar(x.Name) {
			return true
		}
		// a package-level `var x any [= iface-typed init]` marks it too —
		// global names resolve through the index, not the local scopes.
		// Only when no local binding declares the name: a shadowing
		// `var s []int` must not inherit a global `var s any`'s mark.
		if c.fs.lookupBinding(x.Name) != nil {
			return false
		}
		if c.pkg != nil && c.pkg.Index != nil {
			if vd := runtime.ConcreteIndex(c.pkg.Index).Vars[x.Name]; vd != nil {
				if vs, ok := vd.Spec.(*ast.ValueSpec); ok {
					// the package var's declared type resolves in
					// package scope — a local shadow must not
					// relabel it.
					if vs.Type != nil && c.isIfaceTypeExprPkg(vs.Type) {
						return true
					}
					if vs.Type == nil && len(vs.Values) > 0 {
						vi := vd.NameIdx
						if len(vs.Values) == 1 {
							vi = 0
						}
						if vi < len(vs.Values) && c.isIfaceExpr(vs.Values[vi]) {
							return true
						}
					}
				}
			}
		}
	}
	return false
}

// ifaceExprOpTyp is the static type of an expression isIfaceExpr accepts.
func (c *compiler) ifaceExprOpTyp(e ast.Expr) opTyp {
	t := opTyp{iface: true}
	switch x := ast.Unparen(e).(type) {
	case *ast.CallExpr:
		if c.conversionCall(x) {
			t.ifaceTe = x.Fun
		} else if lit, ok := x.Fun.(*ast.FuncLit); ok {
			t.ifaceTe = lit.Type.Results.List[0].Type
		} else {
			return c.callOpTyp(x)
		}
	case *ast.TypeAssertExpr:
		t.ifaceTe = x.Type
	case *ast.Ident:
		t.ifaceTe, t.ifaceFile = c.ifaceIdentTypExpr(x, 4)
	}
	return t
}

// ifaceOpTyp is staticOpTyp with iface also set when te names an interface,
// as the type of an element or a pointee can.
func (c *compiler) ifaceOpTyp(e ast.Expr) opTyp {
	return c.withIface(c.staticOpTyp(e))
}

// withIface sets iface on t when te names an interface. It drops the
// spelling of an anonymous interface whose identity depends on the package
// that declares it: evaluated here, `seal()` would be this package's method.
func (c *compiler) withIface(t opTyp) opTyp {
	if !t.iface && !t.untyped && c.isIfaceTyp(t.te, t.teFile) {
		t = opTyp{iface: true, ifaceTe: t.te, ifaceFile: t.teFile}
	}
	if it, ok := ast.Unparen(t.ifaceTe).(*ast.InterfaceType); ok {
		for _, m := range it.Methods.List {
			if len(m.Names) == 0 || !m.Names[0].IsExported() {
				t.ifaceTe, t.ifaceFile = nil, nil
				break
			}
		}
	}
	return t
}

// isIfaceOperand reports whether e is a comparison operand of interface
// type. It extends isIfaceExpr by the static type of e, such as the result
// of a method or a type that another package declares.
func (c *compiler) isIfaceOperand(e ast.Expr) bool {
	return c.isIfaceExpr(e) || c.ifaceOpTyp(e).iface
}

// isIfaceTyp reports whether the type te, spelled in file (nil for the file
// being compiled), is an interface, following declarations and aliases.
func (c *compiler) isIfaceTyp(te ast.Expr, file *syntax.File) bool {
	if te == nil {
		return false
	}
	if file != nil {
		saved := c.pkgScopeTyp
		c.pkgScopeTyp = file
		defer func() { c.pkgScopeTyp = saved }()
	}
	return c.ifaceShape(c.unfoldTypExpr(te, 8), 8)
}

// unaliasTypExpr follows alias declarations (`type A = uint8`) to the
// aliased type expression; any other type expression returns as is.
func (c *compiler) unaliasTypExpr(te ast.Expr, depth int) ast.Expr {
	for ; depth > 0; depth-- {
		id, ok := ast.Unparen(te).(*ast.Ident)
		if !ok {
			return te
		}
		info, found := c.resolveName(id.Name)
		if !found || info.tspec == nil || !info.tspec.Assign.IsValid() {
			return te
		}
		te = info.tspec.Type
	}
	return te
}

// opTyp is an operand's statically-known type picture for the
// assignability gate (opCmpGate): te is the declared type expression
// when one is statically known, untyped marks an untyped constant (it
// adopts the other operand's type), and iface marks an interface-typed
// operand (equality compares dynamic pairs — any two types may
// answer). A zero opTyp means "unknown": the gate leaves the op
// evaluating.
type opTyp struct {
	te         ast.Expr
	untyped    bool
	iface      bool
	nilOperand bool // the literal `nil` — untyped, but only nilable types adopt it
	// dte is an untyped operand's default type expression — the type it
	// binds at `x := e` — so a later comparison gates on the bound
	// type (`x := 1 + 2` is int, `x := 'a'` is rune) rather than
	// staying adoption-shaped forever.
	dte ast.Expr
	// deferred marks an operand whose static type is a deferred fact
	// (a package member the index couldn't answer): callers emit an
	// OpTypGate CallSite that resolves it at run time instead of
	// guessing unknown and dropping the fact. dexpr is the value
	// expression the deferred question asks about — the operand
	// itself, or the initializer a binding inherited the deferral
	// from (`var y = p.C` asks about p.C, not y).
	deferred bool
	dexpr    ast.Expr
	// logical marks `!x`, `x && y`, `x || y` whose operand types are
	// opaque: the result is SOME bool-flavoured type (the operand's
	// named bool type, or builtin bool), so its size and alignment are
	// always bool's — unsafe.Sizeof/Alignof may answer without
	// evaluating the expression.
	logical bool
	// elLit is a `[...]T` composite literal whose length the compile
	// time fold could not resolve — callers that must not evaluate the
	// operand (unsafe.Sizeof/Alignof) emit the key positions for a
	// runtime fold instead of evaluating the elements.
	elLit *ast.CompositeLit
	// elPos, parallel to elLit.Elts, bakes the key positions the
	// decl-scope fold could still see at capture time: a later emit
	// may run in a scope that shadows the literal's key names, so a
	// foldable key becomes an int const instead of an emitted expr.
	elPos []constant.Value
	// elFile is the file a package-var literal was declared in —
	// set only when the literal is re-derived at a use site. Keys
	// that did not fold emit an OpEvalFragment fragment over it so their
	// names resolve in the decl's package scope rather than in the
	// use site's (a local shadow must not rebind them).
	elFile *syntax.File
	// teFile is the file a package decl spelled te in — set when the
	// operand's type re-derives from a package var spec, so a
	// use-site local type or const of the same name cannot shadow
	// the decl's spelling.
	teFile *syntax.File
	// ifaceTe spells the interface type of an operand whose iface is set,
	// and ifaceFile is to it what teFile is to te. It is apart from te
	// because the comparison gates read a set te as a concrete type.
	ifaceTe   ast.Expr
	ifaceFile *syntax.File
	// maybeUntyped marks a deferred operand whose package is not yet
	// materialized (IndexedOnly): compile cannot tell whether the
	// member is an untyped const, so the run-time gate treats an
	// untyped-const resolution as adopting, a typed one as gated.
	maybeUntyped bool
}

// staticOpTyp resolves the statically-known type of an operand
// expression. Only shapes whose type is written or directly inferrable
// resolve — declared vars/params/consts, fields of known named structs,
// conversions, single-result calls of declared functions, builtins with
// fixed result types — everything else is "unknown" and the gate stays
// silent, matching the pre-gate evaluation.
func (c *compiler) staticOpTyp(e ast.Expr) opTyp {
	if e == nil || c.opTypDepth >= 8 {
		return opTyp{}
	}
	// package-level var/const initializers feed back through identOpTyp
	// (`const a = b`) — the depth cap bounds a named cycle.
	c.opTypDepth++
	defer func() { c.opTypDepth-- }()
	if c.isIfaceExpr(e) {
		return c.ifaceExprOpTyp(e)
	}
	switch x := ast.Unparen(e).(type) {
	case *ast.BasicLit:
		return opTyp{untyped: true, dte: defaultLitTyp(x)}
	case *ast.Ident:
		return c.identOpTyp(x)
	case *ast.SelectorExpr:
		return c.selOpTyp(x)
	case *ast.CallExpr:
		return c.callOpTyp(x)
	case *ast.IndexExpr:
		ot := c.staticOpTyp(x.X)
		// the element is a subexpr of the operand's spelling —
		// its names resolve in the same decl file.
		return opTyp{te: c.elemTypExpr(ot.te, ot.teFile, 4), teFile: ot.teFile}
	case *ast.SliceExpr:
		// a subslice keeps its type (so does a substring) — except an
		// array operand, which reads a slice of its elements, and so
		// does *A[:] on a pointer to array.
		ot := c.staticOpTyp(x.X)
		ue := ast.Unparen(c.unfoldScopedTypExpr(ot.te, ot.teFile, 4))
		if st, ok := ue.(*ast.StarExpr); ok {
			ue = ast.Unparen(c.unfoldScopedTypExpr(st.X, ot.teFile, 3))
		}
		if at, ok := ue.(*ast.ArrayType); ok && at.Len != nil {
			return opTyp{te: &ast.ArrayType{Lbrack: at.Lbrack, Elt: at.Elt}, teFile: ot.teFile}
		}
		return ot
	case *ast.StarExpr:
		// *p dereferences a pointer-typed operand
		ot := c.staticOpTyp(x.X)
		return opTyp{te: c.starBaseTypExpr(ot.te, ot.teFile, 4), teFile: ot.teFile}
	case *ast.TypeAssertExpr:
		if x.Type == nil {
			return opTyp{} // a type switch's guard, not an operand
		}
		return opTyp{te: x.Type}
	case *ast.UnaryExpr:
		switch x.Op {
		case token.NOT:
			// a negated constant stays an untyped bool — it adopts
			// into a named operand (`f == !false`).
			xt := c.staticOpTyp(x.X)
			if xt.untyped {
				return opTyp{te: &ast.Ident{Name: "bool"}, untyped: true, dte: &ast.Ident{Name: "bool"}}
			}
			if xt.te == nil {
				// `!v` is SOME bool but which is unknowable when the
				// operand's type is opaque — `f() == b` with `type B
				// bool` returning B must not gate on a guessed bool.
				return opTyp{logical: true}
			}
			if te := c.namedBoolTyp(xt); te != nil {
				return opTyp{te: te} // !v keeps a named bool's type
			}
			return opTyp{te: &ast.Ident{Name: "bool"}}
		case token.SUB, token.ADD, token.XOR:
			return c.staticOpTyp(x.X) // -x/+x/^x keeps the operand's type
		case token.ARROW:
			ot := c.staticOpTyp(x.X)
			return opTyp{te: c.chanElemTypExpr(ot.te, ot.teFile, 4), teFile: ot.teFile}
		case token.AND:
			// &x answers a pointer to x's static type — `i == &d`
			// mismatches int and *D. An operand without a static
			// type keeps the address opaque.
			t := c.staticOpTyp(x.X)
			if t.te != nil {
				return opTyp{te: &ast.StarExpr{X: t.te}}
			}
			if t.ifaceTe != nil {
				return opTyp{te: &ast.StarExpr{X: t.ifaceTe}, teFile: t.ifaceFile}
			}
			return opTyp{}
		}
		return opTyp{}
	case *ast.BinaryExpr:
		switch x.Op {
		case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
			// a comparison's result is always an untyped bool — it
			// adopts into a named operand (`f == (x < y)` with
			// `type B bool` is a B), constant operands or not.
			return opTyp{te: &ast.Ident{Name: "bool"}, untyped: true, dte: &ast.Ident{Name: "bool"}}
		case token.LAND, token.LOR:
			// a constant-only predicate is itself an untyped bool
			// constant — it adopts into a named operand (`f && (1 ==
			// 1)`), like any untyped literal.
			ux := c.staticOpTyp(x.X)
			uy := c.staticOpTyp(x.Y)
			if (ux.untyped || ux.nilOperand) && (uy.untyped || uy.nilOperand) {
				return opTyp{te: &ast.Ident{Name: "bool"}, untyped: true, dte: &ast.Ident{Name: "bool"}}
			}
			// `v && true` with `type B bool` is a B.
			if te := c.logicalNamedTyp(x); te != nil {
				return opTyp{te: te}
			}
			// an operand with no static type leaves the result's bool
			// flavour unknowable — `v && f()` is a B when f returns a
			// named bool; guessing builtin would trap a legal compare.
			if ux.te == nil || uy.te == nil {
				return opTyp{logical: true}
			}
			return opTyp{te: &ast.Ident{Name: "bool"}}
		}
		// a shift types its result by the left operand alone — the
		// count's type never participates (`1 << uint(max)` is not
		// uint). An untyped left operand stays untyped either way:
		// with a constant count the whole shift is an untyped constant
		// (`1 << _W` in math/big), and with a non-constant count the
		// spec converts it to "the type it would assume if the shift
		// expression were replaced by its left operand alone" — the
		// other operand's type in `m & (1 << n)` (io/fs's
		// FileMode.String), int only when nothing else types it. Both
		// adopt into the other operand, so the gate stays silent, and
		// a binding takes the default type.
		if x.Op == token.SHL || x.Op == token.SHR {
			lt := c.staticOpTyp(x.X)
			if lt.te != nil {
				return lt
			}
			if lt.untyped {
				return opTyp{untyped: true, dte: lt.dte}
			}
			return opTyp{} // an unknown left operand types the shift unknown
		}
		// arithmetic adopts the operand type: a named side wins; an
		// untyped side gives way (`d + 1` is Duration, `1 + i` is int).
		ux := c.staticOpTyp(x.X)
		if ux.te != nil {
			return ux
		}
		uy := c.staticOpTyp(x.Y)
		if uy.te != nil {
			return uy
		}
		if ux.untyped && uy.untyped {
			// both sides constant: the result stays untyped with the
			// higher-rank kind (`1 + 'a'` is a rune constant, `1 +
			// 1.5` a float) — the bind-time default follows it.
			return opTyp{untyped: true, dte: mergeUntypedDte(ux.dte, uy.dte)}
		}
		// an unknown side keeps the whole expression unknown — `f()
		// + 1` types by f's result, which the static walk can't see.
		return opTyp{}
	case *ast.CompositeLit:
		if at, ok := x.Type.(*ast.ArrayType); ok {
			if el, isEl := at.Len.(*ast.Ellipsis); isEl {
				// [...]T{...}: the declared length is the highest
				// position + 1 (or the element count) — the ellipsis
				// itself carries none. Keys are constant expressions,
				// so positions fold at compile time through
				// scopeConstValue (named consts, hex, arithmetic) and
				// the literal's elements never evaluate.
				// -2 folds in the literal's package scope (a package
				// var's initializer re-derived at a use site whose
				// locals must not shadow the decl's names); -1 folds
				// in the literal's own scope.
				mode := -1
				if c.pkgScopeFold {
					mode = -2
				}
				keyPos := func(e ast.Expr) (int64, bool) {
					cv, _, ok := c.scopeConstVal(e, 0, mode)
					if !ok || cv.Kind() != constant.Int {
						return 0, false
					}
					k, ok := constant.Int64Val(cv)
					if !ok || k < 0 {
						return 0, false
					}
					return k, true
				}
				n, next := int64(0), int64(0)
				known := true
				for _, e := range x.Elts {
					if kv, ok := e.(*ast.KeyValueExpr); ok {
						k, ok := keyPos(kv.Key)
						if !ok {
							known = false
							break
						}
						next = k + 1
					} else {
						next++
					}
					if next > n {
						n = next
					}
				}
				if !known {
					// a key needing scope the compile fold cannot see
					// (an imported const, a typed conversion) still
					// must not evaluate the elements — the caller
					// emits the key positions for a runtime fold.
					// Keys that DO fold here bake their positions:
					// the emit site may sit in a scope that shadows
					// the names the literal's keys resolve through.
					elPos := make([]constant.Value, len(x.Elts))
					for i, e := range x.Elts {
						if kv, ok := e.(*ast.KeyValueExpr); ok {
							if k, ok := keyPos(kv.Key); ok {
								elPos[i] = constant.MakeInt64(k)
							}
						}
					}
					return opTyp{te: x.Type, elLit: x, elPos: elPos}
				}
				return opTyp{te: &ast.ArrayType{
					Lbrack: at.Lbrack,
					Len:    &ast.BasicLit{Kind: token.INT, Value: strconv.FormatInt(n, 10), ValuePos: el.Ellipsis},
					Elt:    at.Elt,
				}}
			}
		}
		return opTyp{te: x.Type}
	case *ast.FuncLit:
		return opTyp{te: x.Type}
	}
	return opTyp{}
}

// identOpTyp resolves an identifier operand's static type: the declared
// or inferrably-recorded type of a local binding, then package-level
// var/const specs. Untyped consts and untyped predeclareds report
// untyped; a type parameter or an inferred shape reports unknown.
func (c *compiler) identOpTyp(id *ast.Ident) opTyp {
	if b := c.fs.lookupBinding(id.Name); b != nil {
		if b.untypedConst {
			return opTyp{untyped: true, dte: b.dte}
		}
		if b.declDefer != nil {
			return opTyp{deferred: true, dexpr: b.declDefer}
		}
		if dc, ok := c.deferCallTemps[id.Name]; ok {
			// an undecidable member call's scratch: its type is the
			// call's own deferred question (`p.T(v)` -> T, or the
			// function's result type — the runtime gate resolves it).
			return opTyp{deferred: true, dexpr: dc.call}
		}
		return opTyp{te: b.declTyp, teFile: b.declTypFile}
	}
	if _, bound := c.binds[id.Name]; bound {
		return opTyp{} // a bound type parameter — its value is opaque here
	}
	// A package-level decl shadows the universe block — `const true =
	// 'a'` binds `true` as a rune here, so index before the literals.
	if c.pkg != nil && c.pkg.Index != nil {
		if vd := runtime.ConcreteIndex(c.pkg.Index).Vars[id.Name]; vd != nil {
			if vs, ok := vd.Spec.(*ast.ValueSpec); ok {
				if vs.Type != nil {
					return opTyp{te: vs.Type, teFile: vd.File}
				}
				// `var x = e` — the initializer at the name's own slot
				// types it. An untyped initializer binds its literal
				// default, like noteDeclTyp's in-function path
				// (`var x = 5` is int).
				if len(vs.Values) == len(vs.Names) && vd.NameIdx < len(vs.Values) {
					rhs := vs.Values[vd.NameIdx]
					// the initializer's names live in the decl's own
					// scope — its file's imports resolve qualifiers
					// and a local binding at the use site must not
					// shadow what the decl's keys resolve to.
					c.pkgScopeFold = true
					savedScope := c.pkgScopeTyp
					c.pkgScopeTyp = vd.File
					t := c.staticOpTyp(rhs)
					c.pkgScopeTyp = savedScope
					c.pkgScopeFold = false
					if !t.untyped {
						// the literal's own decl file wins over
						// a copying var's — `var b = a` in
						// another file still evaluates a's keys
						// under a's imports.
						if t.elLit != nil && t.elFile == nil {
							t.elFile = vd.File
						}
						// the whole initializer walked under vd.File's
						// package scope, so a type it produced is
						// spelled for that file — `var V = -dep.Word(1)`
						// resolves `dep` under the decl's imports, not
						// the use site's. A nested type that already
						// carries its own file keeps it.
						if t.te != nil && t.teFile == nil {
							t.teFile = vd.File
						}
						return t
					}
					// an untyped initializer binds its constant's
					// default type (`var x = 1 + 2` is int like gc).
					return opTyp{te: t.dte}
				}
				// `var a, b = f()` / `var v, ok = m[k]` — name i types
				// by the call's i-th result; a comma-ok second name is
				// bool, the first carries the operand's static type.
				if len(vs.Values) == 1 && len(vs.Names) > 1 {
					savedScope := c.pkgScopeTyp
					c.pkgScopeTyp = vd.File
					t := c.nthResultOpTyp(vs.Values[0], vd.NameIdx)
					c.pkgScopeTyp = savedScope
					if t.te != nil || t.deferred {
						if t.te != nil && t.teFile == nil {
							t.teFile = vd.File
						}
						return t
					}
					if vd.NameIdx == 1 && commaOkStatic(vs.Values[0]) {
						return opTyp{te: &ast.Ident{Name: "bool"}}
					}
					if vd.NameIdx == 0 {
						if t := c.staticOpTyp(vs.Values[0]); t.te != nil {
							return t
						}
					}
				}
			}
			return opTyp{}
		}
		if cd := runtime.ConcreteIndex(c.pkg.Index).Consts[id.Name]; cd != nil {
			if vs, ok := cd.Spec.(*ast.ValueSpec); ok {
				t := vs.Type
				if t == nil {
					t = cd.InheritedType
				}
				if t != nil {
					return opTyp{te: t}
				}
				// the const's own value — a carried spec (`const (a =
				// 1; b)`) reads the inherited list at the name's slot.
				var v ast.Expr
				switch {
				case len(vs.Values) == len(vs.Names) && cd.NameIdx < len(vs.Values):
					v = vs.Values[cd.NameIdx]
				case cd.NameIdx < len(cd.Inherited):
					v = cd.Inherited[cd.NameIdx]
				}
				if v != nil {
					// `const c = Duration(0)` — a typed initializer
					// still types the const; a genuinely untyped one
					// adopts but keeps its kind's default type.
					t := c.staticOpTyp(v)
					if t.te != nil {
						return t
					}
					if t.untyped {
						return opTyp{untyped: true, dte: t.dte}
					}
				}
			}
			return opTyp{untyped: true}
		}
	}
	switch id.Name {
	case "true", "false":
		return opTyp{untyped: true, dte: &ast.Ident{Name: "bool"}}
	case "iota":
		return opTyp{untyped: true, dte: &ast.Ident{Name: "int"}}
	case "nil":
		return opTyp{nilOperand: true}
	}
	return opTyp{}
}

// selOpTyp resolves a selector operand's static type: a field of a
// known named struct type. A package-qualified member (`time.Sunday`),
// or an unknown base reports unknown. A method value has its method's type.
func (c *compiler) selOpTyp(x *ast.SelectorExpr) opTyp {
	if id, ok := x.X.(*ast.Ident); ok {
		// a closer declaration shadows the import name — `v.F` then
		// reads the local's field, never a package member. Under
		// pkgScopeTyp the selector was spelled in a package decl,
		// which use-site locals cannot shadow.
		if c.pkgScopeTyp != nil || c.fs.lookupBinding(id.Name) == nil {
			if ref, isPkg := c.importRef(id.Name); isPkg {
				return c.selPkgMemberOpTyp(x, ref)
			}
		}
	}
	base := c.staticOpTyp(x.X)
	if base.iface {
		return c.methodValueOpTyp(base.ifaceTe, base.ifaceFile, x.Sel.Name)
	}
	if base.te == nil || base.untyped {
		return opTyp{}
	}
	te, teFile := c.fieldTypExpr(base.te, base.teFile, x.Sel.Name, 4)
	if te == nil {
		// a selector through a pointer reads the pointee's fields
		// the same way — `p.A` on a *Pair is Pair's A.
		if sb := c.starBaseTypExpr(base.te, base.teFile, 4); sb != nil {
			te, teFile = c.fieldTypExpr(sb, base.teFile, x.Sel.Name, 4)
		}
	}
	if te == nil {
		return c.methodValueOpTyp(base.te, base.teFile, x.Sel.Name)
	}
	if c.isIfaceTypeExpr(te) {
		return opTyp{iface: true, ifaceTe: te, ifaceFile: teFile}
	}
	return opTyp{te: te, teFile: teFile}
}

// methodValueOpTyp is the type of the method value te.name.
func (c *compiler) methodValueOpTyp(te ast.Expr, file *syntax.File, name string) opTyp {
	if ft, ftFile := c.methodFuncTyp(te, file, name); ft != nil {
		return opTyp{te: ft, teFile: ftFile}
	}
	return opTyp{}
}

// valueSpecMemberOpTyp types one name of a foreign package's var/const
// spec: the written type when present (carried specs reuse the
// inherited type like valueSpec), else the value expression at the
// name's slot. Both read through scopeOperandExpr/scopeSpecType so the
// names inside resolve with the declaring file's scope.
func (c *compiler) valueSpecMemberOpTyp(p *runtime.Package, d *index.Decl, isConst bool) opTyp {
	vs, ok := d.Spec.(*ast.ValueSpec)
	if !ok {
		return opTyp{}
	}
	effType := vs.Type
	var val ast.Expr
	if isConst && len(vs.Values) == 0 {
		effType = d.InheritedType
		if d.NameIdx < len(d.Inherited) {
			val = d.Inherited[d.NameIdx]
		}
	} else if d.NameIdx < len(vs.Values) {
		val = vs.Values[d.NameIdx]
	}
	if effType != nil {
		te := c.scopeSpecType(p, d.File, effType)
		if te == nil {
			return opTyp{}
		}
		if c.isIfaceTypeExpr(te) {
			return opTyp{iface: true, ifaceTe: te}
		}
		return opTyp{te: te}
	}
	if val == nil {
		return opTyp{}
	}
	scoped := c.scopeOperandExpr(p, d.File, val)
	if scoped == nil {
		return opTyp{}
	}
	t := c.staticOpTyp(scoped)
	if !isConst && t.untyped {
		// a var binds an untyped initializer's default type like gc —
		// `var V = 'q'` declares a rune, so `V == i` mismatches.
		return opTyp{te: t.dte}
	}
	return t
}

// scopeOperandExpr is scopeSpecType for a package-level VALUE
// expression (a var/const spec's initializer): an ident naming the
// declaring package's own top-level decl qualifies through the caller's
// import name for that package, and a selector's qualifier binds the
// declaring file's own import ref via synthImportName — the same
// qualifier in the caller may name a different package, or none.
// nil means a name cannot be
// resolved without the declaring scope (a dot import, a foreign
// constant chain the depth cap cut off): the operand stays opaque
// rather than risk reading a caller-side name. A FuncLit scopes its
// signature only — its body's names belong to the function's own
// scope, which static typing never inspects.
func (c *compiler) scopeOperandExpr(p *runtime.Package, sf *syntax.File, e ast.Expr) ast.Expr {
	if e == nil {
		return nil
	}
	switch t := ast.Unparen(e).(type) {
	case *ast.BasicLit:
		return t
	case *ast.Ident:
		if p == c.pkg {
			return t
		}
		// a declaring-package decl shadows the universe block — `const
		// true = 'a'` binds `true` there, so the index wins.
		if runtime.ConcreteIndex(p.Index).Consts[t.Name] != nil || runtime.ConcreteIndex(p.Index).Vars[t.Name] != nil ||
			runtime.ConcreteIndex(p.Index).Funcs[t.Name] != nil || runtime.ConcreteIndex(p.Index).Types[t.Name] != nil {
			name := c.callerImportName(p.Path)
			if name == "" {
				return nil // the caller cannot spell p — opaque, not a wrong name
			}
			return &ast.SelectorExpr{X: &ast.Ident{Name: name}, Sel: ast.NewIdent(t.Name)}
		}
		if universeIdent(t.Name) {
			// the bare ident reads the CALLER's scope back — keep it
			// only when the caller cannot rebind it to a closer or
			// package-level decl that differs from the universe one.
			if !c.callerShadows(t.Name) {
				return t
			}
		}
		return nil
	case *ast.SelectorExpr:
		if id, ok := t.X.(*ast.Ident); ok {
			if ref, ok := c.pkgImportRef(p, sf, id.Name); ok {
				return &ast.SelectorExpr{X: &ast.Ident{Name: c.synthImportName(ref)}, Sel: t.Sel}
			}
		}
		// `v.F` on the package's own value: scope the base, keep Sel.
		if x := c.scopeOperandExpr(p, sf, t.X); x != nil {
			return &ast.SelectorExpr{X: x, Sel: t.Sel}
		}
		return nil
	case *ast.UnaryExpr:
		if x := c.scopeOperandExpr(p, sf, t.X); x != nil {
			return &ast.UnaryExpr{OpPos: t.OpPos, Op: t.Op, X: x}
		}
		return nil
	case *ast.BinaryExpr:
		x := c.scopeOperandExpr(p, sf, t.X)
		y := c.scopeOperandExpr(p, sf, t.Y)
		if x != nil && y != nil {
			return &ast.BinaryExpr{X: x, OpPos: t.OpPos, Op: t.Op, Y: y}
		}
		return nil
	case *ast.CallExpr:
		fun := c.scopeOperandExpr(p, sf, t.Fun)
		if fun == nil {
			return nil
		}
		args := make([]ast.Expr, len(t.Args))
		for i, a := range t.Args {
			args[i] = c.scopeOperandExpr(p, sf, a)
			if args[i] == nil {
				return nil
			}
		}
		return &ast.CallExpr{Fun: fun, Lparen: t.Lparen, Args: args, Ellipsis: t.Ellipsis, Rparen: t.Rparen}
	case *ast.IndexExpr:
		x := c.scopeOperandExpr(p, sf, t.X)
		i := c.scopeOperandExpr(p, sf, t.Index)
		if x != nil && i != nil {
			return &ast.IndexExpr{X: x, Lbrack: t.Lbrack, Index: i, Rbrack: t.Rbrack}
		}
		return nil
	case *ast.IndexListExpr:
		x := c.scopeOperandExpr(p, sf, t.X)
		if x == nil {
			return nil
		}
		indices := make([]ast.Expr, len(t.Indices))
		for i, ix := range t.Indices {
			indices[i] = c.scopeOperandExpr(p, sf, ix)
			if indices[i] == nil {
				return nil
			}
		}
		return &ast.IndexListExpr{X: x, Lbrack: t.Lbrack, Indices: indices, Rbrack: t.Rbrack}
	case *ast.SliceExpr:
		x := c.scopeOperandExpr(p, sf, t.X)
		l := c.scopeOperandExpr(p, sf, t.Low)
		h := c.scopeOperandExpr(p, sf, t.High)
		m := c.scopeOperandExpr(p, sf, t.Max)
		if x != nil {
			return &ast.SliceExpr{X: x, Lbrack: t.Lbrack, Low: l, High: h, Max: m, Slice3: t.Slice3, Rbrack: t.Rbrack}
		}
		return nil
	case *ast.StarExpr:
		if x := c.scopeOperandExpr(p, sf, t.X); x != nil {
			return &ast.StarExpr{Star: t.Star, X: x}
		}
		return nil
	case *ast.KeyValueExpr:
		k := c.scopeOperandExpr(p, sf, t.Key)
		v := c.scopeOperandExpr(p, sf, t.Value)
		if k != nil && v != nil {
			return &ast.KeyValueExpr{Key: k, Colon: t.Colon, Value: v}
		}
		return nil
	case *ast.CompositeLit:
		te := c.scopeSpecType(p, sf, t.Type)
		if te == nil && t.Type != nil {
			// the spelled type re-scoped to nothing — opaque. An
			// elided inner literal ([][]int{{1}} has a bare {1}) has
			// no type to lose: its elements still re-scope.
			return nil
		}
		elts := make([]ast.Expr, len(t.Elts))
		for i, el := range t.Elts {
			elts[i] = c.scopeOperandExpr(p, sf, el)
			if elts[i] == nil {
				return nil
			}
		}
		return &ast.CompositeLit{Type: te, Lbrace: t.Lbrace, Elts: elts, Rbrace: t.Rbrace, Incomplete: t.Incomplete}
	case *ast.TypeAssertExpr:
		x := c.scopeOperandExpr(p, sf, t.X)
		if x == nil {
			return nil
		}
		return &ast.TypeAssertExpr{X: x, Lparen: t.Lparen, Type: c.scopeSpecType(p, sf, t.Type), Rparen: t.Rparen}
	case *ast.FuncLit:
		te, _ := c.scopeSpecType(p, sf, t.Type).(*ast.FuncType)
		if te == nil {
			return nil
		}
		return &ast.FuncLit{Type: te, Body: t.Body}
	case *ast.Ellipsis:
		if x := c.scopeOperandExpr(p, sf, t.Elt); x != nil {
			return &ast.Ellipsis{Ellipsis: t.Ellipsis, Elt: x}
		}
		return nil
	}
	return nil
}

// callerShadows reports whether a name read bare in a foreign
// package's value expression would pick up a NON-universe meaning in
// the caller's scope — a local binding, a bound type parameter, or a
// package-level decl. Such names cannot be carried through as idents.
func (c *compiler) callerShadows(name string) bool {
	if c.fs.lookupBinding(name) != nil {
		return true
	}
	if _, bound := c.binds[name]; bound {
		return true
	}
	if c.pkg != nil && c.pkg.Index != nil {
		return runtime.ConcreteIndex(c.pkg.Index).Consts[name] != nil || runtime.ConcreteIndex(c.pkg.Index).Vars[name] != nil ||
			runtime.ConcreteIndex(c.pkg.Index).Funcs[name] != nil || runtime.ConcreteIndex(c.pkg.Index).Types[name] != nil
	}
	return false
}

// qualTypSel reports the member name a tagged bound value's typedef
// spells inside its own package — "time.Month" yields "Month" when the
// tag belongs to the package at hand. A foreign or unqualified tag
// keeps the operand opaque rather than risk a wrong spelling.
func qualTypSel(p *runtime.Package, td *runtime.TypeDef) string {
	if td == nil || p == nil {
		return ""
	}
	if sel, ok := strings.CutPrefix(td.Name, p.Name+"."); ok {
		return sel
	}
	return ""
}

// hostScalarTypeDefOf finds the package typedef whose HostScalar Go
// type a raw bound value carries — `time.Second` binds a bare
// time.Duration, not a Named, so its declared-type tag comes from
// matching the host type back to the package's typedef table.
func hostScalarTypeDefOf(p *runtime.Package, v runtime.Value) *runtime.TypeDef {
	return runtime.HostScalarTypedefOf(p, v)
}

// callOpTyp resolves a call operand's static type: conversions spell
// their target type, selected builtins have fixed result types, and a
// declared function or method contributes its single result type.
// Generic instantiations, multi-result calls, and host functions report
// unknown.
func (c *compiler) callOpTyp(x *ast.CallExpr) opTyp {
	if c.conversionCall(x) {
		return opTyp{te: x.Fun}
	}
	switch f := x.Fun.(type) {
	case *ast.Ident:
		// a local binding shadows the package function — `g := func()
		// T() {...}` answers its own signature, not g's.
		if b := c.fs.lookupBinding(f.Name); b != nil {
			if ft, ok := ast.Unparen(b.declTyp).(*ast.FuncType); ok {
				return c.funcTypeResultOpTyp(ft, b.declTypFile)
			}
			return opTyp{}
		}
		// a declared function resolves its result type regardless of
		// arity — the args gate below exists for builtins like len()
		// whose zero-arg form has no meaningful static result.
		if ft, ftFile := c.calleeFuncTyp(x); ft != nil {
			return c.funcTypeResultOpTyp(ft, ftFile)
		}
		if len(x.Args) == 0 {
			return opTyp{}
		}
		// builtin result types apply only when no nearer decl shadows
		// the name (a local `len` variable, a package func `len`).
		if _, found := c.resolveName(f.Name); !found {
			switch f.Name {
			case "len", "cap", "copy":
				return opTyp{te: &ast.Ident{Name: "int"}}
			case "new":
				return opTyp{te: &ast.StarExpr{Star: f.Pos(), X: x.Args[0]}}
			case "make":
				return opTyp{te: x.Args[0]} // make's first arg is a type expr
			case "min", "max":
				// gc: the result takes the first typed argument's
				// type — untyped constants convert to it — or
				// stays untyped when every argument is one.
				var t opTyp
				for _, a := range x.Args {
					at := c.staticOpTyp(a)
					if !at.untyped {
						return at
					}
					if t.dte == nil {
						t = at
					}
				}
				return t
			case "append":
				return c.staticOpTyp(x.Args[0])
			case "recover":
				return opTyp{iface: true}
			case "real", "imag":
				// constant args keep the result an untyped
				// constant; a typed complex arg's component type
				// is left undecided here.
				if !c.argsAllUntyped(x.Args) {
					return opTyp{}
				}
				return opTyp{untyped: true, dte: &ast.Ident{Name: "float64"}}
			case "complex":
				if !c.argsAllUntyped(x.Args) {
					return opTyp{}
				}
				return opTyp{untyped: true, dte: &ast.Ident{Name: "complex128"}}
			}
		}
		return opTyp{}
	case *ast.SelectorExpr:
		if id, ok := f.X.(*ast.Ident); ok && c.fs.lookupBinding(id.Name) == nil {
			// a local binding shadows the import name — `p := …; p.F()`
			// calls the local's member, never the package's.
			if ref, isPkg := c.importRef(id.Name); isPkg {
				// an unindexed package leaves the member question
				// open: `pkg.T(v)` is a conversion whose result
				// carries T's type, `pkg.fn(v)` a call whose result
				// stays opaque — the run-time gate resolves which
				// once the member materializes, and a non-type
				// answer there declines like today.
				res := c.askIndexed(ref)
				if res.Kind != semantics.Found {
					return opTyp{deferred: true, dexpr: x}
				}
				// an indexed source package answers the member's
				// signature: `p.F()` types its result like a local
				// function's, a func-typed member var's declared
				// signature likewise.
				if p := res.Val; p.Index != nil {
					if ot := c.srcMemberOpTyp(p, f.Sel.Name); ot.te != nil {
						if ft, ok2 := ast.Unparen(ot.te).(*ast.FuncType); ok2 {
							return c.funcTypeResultOpTyp(ft, nil)
						}
					}
				}
				return opTyp{} // a host-package function's result is opaque
			}
		}
		// a method call on a known named type resolves to its decl.
		if ft, ftFile := c.calleeFuncTyp(x); ft != nil {
			return c.funcTypeResultOpTyp(ft, ftFile)
		}
		return opTyp{}
	case *ast.IndexExpr, *ast.IndexListExpr:
		// an index access on a func-typed container — `fs[0]()`,
		// `x.f()` — answers its declared signature through the
		// operand's static type; a generic instantiation's FuncType
		// spells type params that funcTypeResultOpTyp rejects.
		if t := c.staticOpTyp(x.Fun); t.te != nil {
			if ft, ok := ast.Unparen(t.te).(*ast.FuncType); ok {
				return c.funcTypeResultOpTyp(ft, t.teFile)
			}
		}
		return opTyp{}
	}
	return opTyp{}
}

// argsAllUntyped reports whether every argument reads as an untyped
// constant — the case where real/imag/complex keep their result
// untyped.
func (c *compiler) argsAllUntyped(args []ast.Expr) bool {
	if len(args) == 0 {
		return false
	}
	for _, a := range args {
		if ot := c.staticOpTyp(a); ot.untyped {
			continue
		}
		return false
	}
	return true
}

// funcTypeResultOpTyp resolves a signature to its single result type —
// only a single-result signature can type an operand; a result spelling
// a declared type parameter is opaque (each instantiation binds it, the
// static name doesn't).
// file is the file the signature was spelled in — a nil file means the
// signature was already re-scoped for the caller (srcMemberOpTyp) or is
// a use-site spelling.
func (c *compiler) funcTypeResultOpTyp(ft *ast.FuncType, file *syntax.File) opTyp {
	if ft == nil || ft.Results == nil || len(ft.Results.List) != 1 {
		return opTyp{}
	}
	res := ft.Results.List[0]
	if len(res.Names) > 1 {
		return opTyp{} // `(a, b T)` is a multi-result signature
	}
	te := res.Type
	if exprMentionsTypeParam(te, ft) {
		return opTyp{}
	}
	iface := c.isIfaceTypeExpr(te)
	if file != nil {
		// the signature was spelled in a package decl file — its type
		// names resolve in package scope, so the use site's local
		// decls and binds cannot rename them.
		iface = c.isIfaceTypeExprPkg(te)
	}
	if iface {
		return opTyp{iface: true, ifaceTe: te, ifaceFile: file}
	}
	return opTyp{te: te, teFile: file}
}

// isIfaceTypeExprPkg is isIfaceTypeExpr for a type expression spelled
// in a package decl: the names a package-level signature writes resolve
// in the package's index scope — a function-local `type I interface{}`
// shadowing a package `type I struct{}` must not relabel the result.
func (c *compiler) isIfaceTypeExprPkg(e ast.Expr) bool {
	switch t := e.(type) {
	case *ast.InterfaceType:
		return true
	case *ast.ParenExpr:
		return c.isIfaceTypeExprPkg(t.X)
	case *ast.Ident:
		if t.NamePos == token.NoPos {
			// synthesized name: the builtin, not the shadow
			return t.Name == "any" || t.Name == "error"
		}
		if c.pkg != nil && c.pkg.Index != nil {
			if tdi := runtime.ConcreteIndex(c.pkg.Index).Types[t.Name]; tdi != nil && tdi.Decl != nil {
				if ts, ok := tdi.Decl.Spec.(*ast.TypeSpec); ok {
					_, iface := ts.Type.(*ast.InterfaceType)
					return iface
				}
			}
		}
		if predeclaredTypeNames[t.Name] {
			return t.Name == "any" || t.Name == "error"
		}
	}
	return false
}

// calleeFuncTyp resolves a call's callee to its signature: a declared
// function or method, or a local binding whose recorded type is a
// FuncType. Builtins, host-package functions, and opaque callees report
// nil. Shared by callOpTyp (result typing) and nthResultOpTyp
// (multi-result binding) so the callee walk lives in one place.
// The signature's decl file rides along: a raw declared signature
// resolves its names in the file that wrote it, while a member's
// srcMemberOpTyp answer is already re-scoped for the caller and needs
// none.
func (c *compiler) calleeFuncTyp(x *ast.CallExpr) (*ast.FuncType, *syntax.File) {
	switch f := x.Fun.(type) {
	case *ast.Ident:
		if b := c.fs.lookupBinding(f.Name); b != nil {
			if ft, ok := ast.Unparen(b.declTyp).(*ast.FuncType); ok {
				return ft, b.declTypFile
			}
			return nil, nil
		}
		if c.pkg != nil && c.pkg.Index != nil {
			if fd := runtime.ConcreteIndex(c.pkg.Index).Funcs[f.Name]; fd != nil {
				return fd.Func.Type, fd.File
			}
		}
	case *ast.SelectorExpr:
		if id, ok := f.X.(*ast.Ident); ok && c.fs.lookupBinding(id.Name) == nil {
			// a local binding shadows the import name, like selOpTyp.
			if ref, isPkg := c.importRef(id.Name); isPkg {
				// an indexed source package answers the member's
				// declared signature — `a, b := p.F()` binds each
				// result's type. Anything else (bound package,
				// unindexed under IndexedOnly) stays opaque.
				if res := c.askIndexed(ref); res.Kind == semantics.Found {
					if p := res.Val; p.Index != nil {
						if ot := c.srcMemberOpTyp(p, f.Sel.Name); ot.te != nil {
							if ft, ok2 := ast.Unparen(ot.te).(*ast.FuncType); ok2 {
								return ft, nil
							}
						}
					}
				}
				return nil, nil
			}
		}
		base := c.staticOpTyp(f.X)
		if base.te == nil {
			return c.methodFuncTyp(base.ifaceTe, base.ifaceFile, f.Sel.Name)
		}
		if ft, file := c.methodFuncTyp(base.te, base.teFile, f.Sel.Name); ft != nil {
			return ft, file
		}
		// a struct field of func type is callable too —
		// `p := S{F: func() int{…}}; p.F()` has a declared signature.
		if fte, ftf := c.structFieldTypExpr(base.te, base.teFile, f.Sel.Name); fte != nil {
			if ft, ok := ast.Unparen(fte).(*ast.FuncType); ok {
				return ft, ftf
			}
		}
	default:
		// a non-decl callee — `fs[0]()`, `g()()` — answers its declared
		// signature through the operand's static type.
		if t := c.staticOpTyp(x.Fun); t.te != nil {
			if ft, ok := ast.Unparen(t.te).(*ast.FuncType); ok {
				return ft, t.teFile
			}
		}
	}
	return nil, nil
}

// nthResultOpTyp resolves the static type a multi-result call binds at
// position i — `a, b := f()` types a by result 0, b by result 1, like
// gc's signature-based typing. A non-call RHS, an opaque callee, or a
// result that spells a declared type parameter reports unknown. A call
// whose callee cannot be resolved reports deferred — without a dexpr,
// because re-emitting the call would run its side effects again; the
// bind sites self-defer the names instead.
func (c *compiler) nthResultOpTyp(e ast.Expr, i int) opTyp {
	x, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok || c.conversionCall(x) {
		return opTyp{}
	}
	ft, ftFile := c.calleeFuncTyp(x)
	if ft == nil || ft.Results == nil {
		if t := c.staticOpTyp(x); t.deferred {
			return opTyp{deferred: true}
		}
		return opTyp{}
	}
	if i == 0 && len(ft.Results.List) == 1 {
		// the single-result walk is the i=0 case.
		return c.funcTypeResultOpTyp(ft, ftFile)
	}
	pos := 0
	for _, res := range ft.Results.List {
		arity := len(res.Names)
		if arity == 0 {
			arity = 1
		}
		if i < pos+arity {
			te := res.Type
			if id, ok := ast.Unparen(te).(*ast.Ident); ok && funcTypeHasParam(ft, id.Name) {
				return opTyp{}
			}
			iface := c.isIfaceTypeExpr(te)
			if ftFile != nil {
				iface = c.isIfaceTypeExprPkg(te)
			}
			if iface {
				return opTyp{iface: true, ifaceTe: te, ifaceFile: ftFile}
			}
			return opTyp{te: te, teFile: ftFile}
		}
		pos += arity
	}
	return opTyp{}
}

// exprMentionsTypeParam reports whether a result type expr spells the
// signature's own type parameters anywhere — `*T`, `[]T`, `map[K]T`
// — not just as a bare `T`. Such a result is opaque to the caller:
// the param binds per instantiation, never as the static name.
func exprMentionsTypeParam(e ast.Expr, ft *ast.FuncType) bool {
	if ft.TypeParams == nil {
		return false
	}
	found := false
	ast.Inspect(ast.Unparen(e), func(n ast.Node) bool {
		if found {
			return false
		}
		if id, ok := n.(*ast.Ident); ok && funcTypeHasParam(ft, id.Name) {
			found = true
		}
		return !found
	})
	return found
}

// funcTypeHasParam reports whether name is one of ft's declared type
// parameters — a result spelling it is opaque to the gate (each
// instantiation binds it differently).
func funcTypeHasParam(ft *ast.FuncType, name string) bool {
	if ft.TypeParams == nil {
		return false
	}
	for _, tp := range ft.TypeParams.List {
		for _, n := range tp.Names {
			if n.Name == name {
				return true
			}
		}
	}
	return false
}

// mergeUntypedDte resolves the default type of an untyped constant
// binary expression: gc keeps the kind with the highest rank — int <
// rune < float64 < complex128 — so `1 + 'a'` binds rune and `1 + 1.5`
// float64. Same-kind operands merge to that kind (string + string);
// anything else can't form a valid untyped constant anyway, so the
// expression reports no default.
func mergeUntypedDte(a, b ast.Expr) ast.Expr {
	an, _ := a.(*ast.Ident)
	bn, _ := b.(*ast.Ident)
	if an == nil || bn == nil {
		return nil
	}
	if an.Name == bn.Name {
		return a
	}
	rank := func(name string) int {
		switch name {
		case "int":
			return 1
		case "rune":
			return 2
		case "float64":
			return 3
		case "complex128":
			return 4
		}
		return 0
	}
	ra, rb := rank(an.Name), rank(bn.Name)
	if ra == 0 || rb == 0 {
		return nil
	}
	if ra > rb {
		return a
	}
	return b
}

// defaultLitTyp names an untyped literal's bind-time default type, like
// gc: 'a' is rune, 1.5 is float64, 1i is complex128.
func defaultLitTyp(lit *ast.BasicLit) *ast.Ident {
	switch lit.Kind {
	case token.INT:
		return &ast.Ident{Name: "int"}
	case token.FLOAT:
		return &ast.Ident{Name: "float64"}
	case token.IMAG:
		return &ast.Ident{Name: "complex128"}
	case token.CHAR:
		return &ast.Ident{Name: "rune"}
	case token.STRING:
		return &ast.Ident{Name: "string"}
	}
	return nil
}

// lenOperandArrayTyp resolves the static type of a len/cap operand to
// its underlying form, looking through one pointer: `len(arr)`, `len(p)`
// with p a *[N]T, and a field selector through a struct or a pointer to
// one (`len(w.a)` with w a *W, `len(s.b)` with s an anonymous struct).
// Nil when unknown.
func (c *compiler) lenOperandArrayTyp(arg ast.Expr) ast.Expr {
	te := c.staticOpTyp(arg).te
	if te == nil {
		if sel, ok := ast.Unparen(arg).(*ast.SelectorExpr); ok {
			xt := c.staticOpTyp(sel.X)
			te, _ = c.structFieldTypExpr(xt.te, xt.teFile, sel.Sel.Name)
		}
	}
	te = c.unfoldTypExpr(te, 8)
	if st, isPtr := te.(*ast.StarExpr); isPtr {
		te = c.unfoldTypExpr(st.X, 8)
	}
	return te
}

// mayInvolveTypeParam reports whether an operand's static type may
// mention one of the bound type parameters — unknown counts as yes.
func (c *compiler) mayInvolveTypeParam(e ast.Expr) bool {
	te := c.staticOpTyp(e).te
	if te == nil {
		return true
	}
	found := false
	ast.Inspect(te, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			if _, bound := c.binds[id.Name]; bound {
				found = true
			}
		}
		return !found
	})
	return found
}

// typeSpecOf resolves a type expression to its declaring TypeSpec — a
// local or package-level named type. Predeclared types, qualified host
// types, type parameters, and unnamed forms have no spec.
func (c *compiler) typeSpecOf(te ast.Expr) *ast.TypeSpec {
	id, ok := ast.Unparen(te).(*ast.Ident)
	if !ok {
		return nil
	}
	info, found := c.resolveName(id.Name)
	if !found || !info.isType {
		return nil
	}
	return info.tspec
}

// typeDeclOf resolves a type expression to its index TypeDeclInfo — the
// named type plus the methods declared on it (leading * stripped, since
// method sets include pointer receivers). Only package-level named
// types index methods; a shadowing local `type` has none.
func (c *compiler) typeDeclOf(te ast.Expr) *index.TypeDeclInfo {
	if c.pkg == nil || c.pkg.Index == nil {
		return nil
	}
	t := ast.Unparen(te)
	if s, ok := t.(*ast.StarExpr); ok {
		t = ast.Unparen(s.X)
	}
	id, ok := t.(*ast.Ident)
	if !ok {
		return nil
	}
	if b := c.fs.lookupBinding(id.Name); b != nil && b.typeDecl {
		return nil
	}
	return runtime.ConcreteIndex(c.pkg.Index).Types[id.Name]
}

// unfoldTypExpr reduces a type expression to its underlying form: a
// named type unfolds through its spec (aliases pass straight through),
// parens unwrap; unnamed and unresolvable forms return as-is. The depth
// cap bounds named cycles (`type A []A`).
func (c *compiler) unfoldTypExpr(te ast.Expr, depth int) ast.Expr {
	if depth <= 0 || te == nil {
		return nil
	}
	t := ast.Unparen(te)
	switch tt := t.(type) {
	case *ast.Ident:
		if b := c.fs.lookupBinding(tt.Name); b != nil {
			if b.typeDecl && b.tspec != nil {
				// a function-local `type` decl — its spec names
				// things in this file's scope like the caller's.
				return c.unfoldTypExpr(b.tspec.Type, depth-1)
			}
			break // a var/const binding shadows the name — opaque
		}
		if _, isUp := c.fs.upmap[tt.Name]; isUp {
			break // a captured var — opaque
		}
		if _, bound := c.binds[tt.Name]; bound {
			break // a bound type parameter — opaque (resolveLitType peels it)
		}
		// A package-level spec's names resolve in its own package's
		// file scope, not the caller's.
		if ts := pkgTypeSpec(c.pkg, tt.Name); ts != nil {
			return c.unfoldSpecType(c.pkg, ts, depth-1)
		}
	case *ast.SelectorExpr:
		// pkg.T resolves through the imported package's source index —
		// `type FuncMap map[string]any` must expose its MapType shape so
		// a composite literal's keys evaluate as expressions.
		if ref, name, ok := c.selTypRef(tt); ok {
			if p, ts := c.selTypeSpec(ref, name); ts != nil {
				return c.unfoldSpecType(p, ts, depth-1)
			}
		}
	}
	return t
}

// unfoldSpecType continues unfoldTypExpr inside the package a type spec
// was declared in: an ident resolves through that package's index, a
// selector's qualifier through the imports of the spec's own file —
// never the caller's file, where the same qualifier may point at a
// different package. The leaf type keeps names of its declaring package,
// which the caller's scope could mis-resolve — scopeSpecType re-scopes
// them before the expr escapes.
func (c *compiler) unfoldSpecType(p *runtime.Package, ts *ast.TypeSpec, depth int) ast.Expr {
	if depth <= 0 || ts == nil {
		return nil
	}
	t := ast.Unparen(ts.Type)
	switch tt := t.(type) {
	case *ast.Ident:
		if ts2 := pkgTypeSpec(p, tt.Name); ts2 != nil {
			return c.unfoldSpecType(p, ts2, depth-1)
		}
	case *ast.SelectorExpr:
		if p2, ts2 := c.selTypeSpecIn(p, ts, tt); ts2 != nil {
			return c.unfoldSpecType(p2, ts2, depth-1)
		}
	}
	return c.scopeSpecType(p, specFileOf(p, ts.Pos()), t)
}

// scopeSpecType rewrites a spec's leaf type so its names resolve with
// the scope they were declared in, not the caller's. A bare ident
// naming a package-level type of p becomes pkg.T through the caller's
// import name for p — inside the caller's own package the ident
// already resolves there, so it stays bare. A selector's qualifier
// binds the spec file's own import ref via synthImportName — the same
// qualifier in the caller may name a different package, or none.
// Composite forms recurse; anything else returns as-is.
func (c *compiler) scopeSpecType(p *runtime.Package, sf *syntax.File, e ast.Expr) ast.Expr {
	return c.scopeSpecTypeNames(p, sf, e, nil)
}

// scopeSpecTypeNames is scopeSpecType with a set of names that bind
// locally inside the spec — a FuncType's declared type parameters:
// `func F[T any](v T) T` keeps its T a bare ident even when the
// declaring package also has a `type T int`, since the parameter
// shadows it for the signature's whole extent.
func (c *compiler) scopeSpecTypeNames(p *runtime.Package, sf *syntax.File, e ast.Expr, tparams map[string]bool) ast.Expr {
	switch t := ast.Unparen(e).(type) {
	case *ast.Ident:
		if tparams[t.Name] {
			return t
		}
		if p != c.pkg && pkgTypeSpec(p, t.Name) != nil {
			name := c.callerImportName(p.Path)
			if name == "" {
				// the caller cannot spell p — mint an unspellable
				// qualifier that binds p's ref directly, like the
				// selector arm does, instead of going opaque.
				ref := &runtime.ImportRef{
					Path: p.Path,
					Load: func(string) (*runtime.Package, error) {
						return p, nil
					},
				}
				name = c.synthImportName(ref)
			}
			return &ast.SelectorExpr{X: &ast.Ident{Name: name}, Sel: &ast.Ident{Name: t.Name}}
		}
		if p != c.pkg && predeclaredTypeNames[t.Name] && c.pkgDeclares(t.Name) {
			// the caller's own func any or type string does not rename
			// p's use of the predeclared type
			if t.Name == "any" {
				return &ast.InterfaceType{Interface: t.Pos(), Methods: &ast.FieldList{}}
			}
			return &ast.Ident{Name: t.Name}
		}
		return t
	case *ast.SelectorExpr:
		if id, ok := t.X.(*ast.Ident); ok {
			if ref, ok := c.pkgImportRef(p, sf, id.Name); ok {
				return &ast.SelectorExpr{X: &ast.Ident{Name: c.synthImportName(ref)}, Sel: t.Sel}
			}
		}
		return t
	case *ast.ArrayType:
		e := c.scopeSpecTypeNames(p, sf, t.Elt, tparams)
		if e == nil {
			return nil
		}
		nl := t.Len
		if nl != nil {
			// the length expression's names live in the declaring
			// file's scope too — `[dep3.Size]T` must not reach the
			// caller unscoped or emitLenFolds evaluates `dep3` there.
			// `[...]T` carries an Ellipsis — nothing to re-scope, and
			// scoping it would drop the whole array type.
			if _, isEllipsis := nl.(*ast.Ellipsis); !isEllipsis {
				nl = c.scopeOperandExpr(p, sf, nl)
				if nl == nil {
					return nil
				}
			}
		}
		if e != t.Elt || nl != t.Len {
			return &ast.ArrayType{Lbrack: t.Lbrack, Len: nl, Elt: e}
		}
		return t
	case *ast.MapType:
		k, v := c.scopeSpecTypeNames(p, sf, t.Key, tparams), c.scopeSpecTypeNames(p, sf, t.Value, tparams)
		if k == nil || v == nil {
			return nil
		}
		if k != t.Key || v != t.Value {
			return &ast.MapType{Map: t.Map, Key: k, Value: v}
		}
		return t
	case *ast.StarExpr:
		x := c.scopeSpecTypeNames(p, sf, t.X, tparams)
		if x == nil {
			return nil
		}
		if x != t.X {
			return &ast.StarExpr{Star: t.Star, X: x}
		}
		return t
	case *ast.ChanType:
		v := c.scopeSpecTypeNames(p, sf, t.Value, tparams)
		if v == nil {
			return nil
		}
		if v != t.Value {
			return &ast.ChanType{Begin: t.Begin, Arrow: t.Arrow, Dir: t.Dir, Value: v}
		}
		return t
	case *ast.Ellipsis:
		e := c.scopeSpecTypeNames(p, sf, t.Elt, tparams)
		if e == nil {
			return nil
		}
		if e != t.Elt {
			return &ast.Ellipsis{Ellipsis: t.Ellipsis, Elt: e}
		}
		return t
	case *ast.ParenExpr:
		x := c.scopeSpecTypeNames(p, sf, t.X, tparams)
		if x == nil {
			return nil
		}
		if x != t.X {
			return &ast.ParenExpr{Lparen: t.Lparen, X: x, Rparen: t.Rparen}
		}
		return t
	case *ast.StructType:
		fs := c.scopeFieldListNames(p, sf, t.Fields, tparams)
		if fs == nil {
			if t.Fields != nil {
				return nil
			}
		} else if fs != t.Fields {
			return &ast.StructType{Struct: t.Struct, Fields: fs, Incomplete: t.Incomplete}
		}
		return t
	case *ast.InterfaceType:
		ms := c.scopeFieldListNames(p, sf, t.Methods, tparams)
		if ms == nil {
			if t.Methods != nil {
				return nil
			}
		} else if ms != t.Methods {
			return &ast.InterfaceType{Interface: t.Interface, Methods: ms, Incomplete: t.Incomplete}
		}
		return t
	case *ast.FuncType:
		inner := tparams
		if t.TypeParams != nil {
			inner = map[string]bool{}
			for n := range tparams {
				inner[n] = true
			}
			for _, tp := range t.TypeParams.List {
				for _, n := range tp.Names {
					inner[n.Name] = true
				}
			}
		}
		var dirty bool
		params, results := t.Params, t.Results
		if fs := c.scopeFieldListNames(p, sf, t.Params, inner); fs == nil && t.Params != nil {
			return nil
		} else if fs != t.Params {
			params, dirty = fs, true
		}
		if fs := c.scopeFieldListNames(p, sf, t.Results, inner); fs == nil && t.Results != nil {
			return nil
		} else if fs != t.Results {
			results, dirty = fs, true
		}
		if dirty {
			return &ast.FuncType{Func: t.Func, TypeParams: t.TypeParams, Params: params, Results: results}
		}
		return t
	case *ast.IndexExpr:
		x := c.scopeSpecTypeNames(p, sf, t.X, tparams)
		i := c.scopeSpecTypeNames(p, sf, t.Index, tparams)
		if x == nil || i == nil {
			return nil
		}
		if x != t.X || i != t.Index {
			return &ast.IndexExpr{X: x, Lbrack: t.Lbrack, Index: i, Rbrack: t.Rbrack}
		}
		return t
	case *ast.IndexListExpr:
		x := c.scopeSpecTypeNames(p, sf, t.X, tparams)
		if x == nil {
			return nil
		}
		dirty := x != t.X
		args := make([]ast.Expr, len(t.Indices))
		for i, a := range t.Indices {
			if args[i] = c.scopeSpecTypeNames(p, sf, a, tparams); args[i] == nil {
				return nil
			}
			dirty = dirty || args[i] != a
		}
		if dirty {
			return &ast.IndexListExpr{X: x, Lbrack: t.Lbrack, Indices: args, Rbrack: t.Rbrack}
		}
		return t
	}
	return e
}

// scopeFieldList re-scopes the types of one field list (struct fields,
// interface methods, func params/results), returning it unchanged when
// no field's type needed rewriting.
func (c *compiler) scopeFieldListNames(p *runtime.Package, sf *syntax.File, fl *ast.FieldList, tparams map[string]bool) *ast.FieldList {
	if fl == nil {
		return nil
	}
	var dirty bool
	list := make([]*ast.Field, len(fl.List))
	for i, f := range fl.List {
		nt := c.scopeSpecTypeNames(p, sf, f.Type, tparams)
		if nt == nil {
			return nil // a field type the caller cannot spell — the
			// whole spec is opaque rather than half-scoped
		}
		if nt != f.Type {
			dirty = true
			nf := *f
			nf.Type = nt
			list[i] = &nf
		} else {
			list[i] = f
		}
	}
	if !dirty {
		return fl
	}
	return &ast.FieldList{Opening: fl.Opening, List: list, Closing: fl.Closing}
}

// callerImportName returns the qualifier under which the caller's file
// reaches pkgPath — the import's local name. When the caller does not
// import the package the result is empty: a bare path element like
// `time` could otherwise pick up a same-named caller decl, which
// belongs to a different scope entirely, so unspellable means the
// caller must treat the re-scoped expression as unknown instead.
func (c *compiler) callerImportName(pkgPath string) string {
	if c.pkg != nil && c.file != nil {
		for name, ref := range c.pkg.Scopes[c.file] {
			if ref != nil && ref.Path == pkgPath && token.IsIdentifier(name) {
				return name
			}
		}
	}
	return ""
}

// synthImportName mints the qualifier a re-scoped expression uses for a
// foreign package's own import — the caller need not import that
// package at all, so the name binds the ref directly in synthImports
// (importRef resolves it) rather than re-spelling it through the
// caller's import list. The ".imp:" prefix can never collide with a
// declared identifier.
func (c *compiler) synthImportName(ref *runtime.ImportRef) string {
	// the mint is globally unique — same-path packages in different
	// sessions never share a qualifier, so the runtime registry below
	// can only hand back this session's own ref.
	name := runtime.MintSynthImportName(ref)
	if c.synthImports == nil {
		c.synthImports = map[string]*runtime.ImportRef{}
	}
	c.synthImports[name] = ref
	return name
}

// pkgDispName spells a package for gate diagnostics the way gc does —
// the package clause's name, not an import alias or a synthesized
// qualifier's minted text.
// semantics: fact (messages only) — semantics is unchanged, but the
// diagnostic wording must match gc's. When the lookup is Deferred the
// runtime trap prints the same resolved name.
func (c *compiler) pkgDispName(ref *runtime.ImportRef) string {
	if res := c.askIndexed(ref); res.Kind == semantics.Found && res.Val.Name != "" {
		return res.Val.Name
	}
	if i := strings.LastIndexByte(ref.Path, '/'); i >= 0 {
		return ref.Path[i+1:]
	}
	return ref.Path
}

// selTypeSpecIn resolves a pkg.T selector written inside a type spec of
// package p — the qualifier names an import of the spec's own file.
func (c *compiler) selTypeSpecIn(p *runtime.Package, ts *ast.TypeSpec, se *ast.SelectorExpr) (*runtime.Package, *ast.TypeSpec) {
	id, ok := se.X.(*ast.Ident)
	if !ok {
		return nil, nil
	}
	sf := specFileOf(p, ts.Pos())
	if sf == nil {
		return nil, nil
	}
	ref, ok := c.pkgImportRef(p, sf, id.Name)
	if !ok {
		return nil, nil
	}
	return c.selTypeSpec(ref, se.Sel.Name)
}

// specFileOf returns the source file holding a declaration position,
// or nil when the package cannot map it back.
func specFileOf(p *runtime.Package, pos token.Pos) *syntax.File {
	if p == nil || p.Fset == nil || p.FileByName == nil || !pos.IsValid() {
		return nil
	}
	return p.FileByName[p.Fset.PositionFor(pos, false).Filename]
}

// pkgTypeSpec returns the spec a package-level type name declares —
// nil when the package is not source-indexed or the name declares no
// type.
func pkgTypeSpec(p *runtime.Package, name string) *ast.TypeSpec {
	if p == nil || p.Index == nil {
		return nil
	}
	return runtime.ConcreteIndex(p.Index).TypeSpec(name)
}

// selTypeSpec resolves an imported package's member name to the
// package and the type spec declaring it — nil when the name is not a
// source-indexed type there.
// semantics: fact — pkg.T's TypeSpec decides composite-literal key
// types and conversions.
func (c *compiler) selTypeSpec(ref *runtime.ImportRef, name string) (*runtime.Package, *ast.TypeSpec) {
	res := c.askIndexed(ref)
	if res.Kind != semantics.Found {
		return nil, nil
	}
	p := res.Val
	if ts := pkgTypeSpec(p, name); ts != nil {
		return p, ts
	}
	return nil, nil
}

// pkgImportRef resolves name to an import ref inside file sf of
// package p: first by the recorded local name, then by the package
// clause when it differs from the path's last element — the same
// real-name fallback importRef applies for the caller's file.
// semantics: fact — name resolution itself when a package clause
// differs from its path's last element.
func (c *compiler) pkgImportRef(p *runtime.Package, sf *syntax.File, name string) (*runtime.ImportRef, bool) {
	if ref, ok := p.Scopes[sf][name]; ok {
		return ref, true
	}
	// Go lets no file import a name its package declares, so such a name
	// needs no probe of the imports.
	if ix := runtime.ConcreteIndex(p.Index); ix != nil {
		if _, declared := ix.Lookup(name); declared {
			return nil, false
		}
	}
	for _, ref := range p.Imports[sf] {
		if ref.Alias != "" {
			continue
		}
		// The package clause is available without materializing the
		// import; indexing every candidate here would make even strict
		// lazy compilation load packages the program never touches.
		if runtime.ImportPackageName(ref) == name {
			return ref, true
		}
	}
	return nil, false
}

// unfoldScopedTypExpr unfolds a decl-scope spelling: names in te
// resolve in file's package scope, so a use-site local that shadows
// an import name does not rebind a qualified `pkg.T` the decl wrote.
func (c *compiler) unfoldScopedTypExpr(te ast.Expr, file *syntax.File, depth int) ast.Expr {
	saved := c.pkgScopeTyp
	c.pkgScopeTyp = file
	defer func() { c.pkgScopeTyp = saved }()
	return c.unfoldTypExpr(te, depth)
}

// elemTypExpr resolves the element type of an indexing operand — an
// array/slice's Elt or a map's Value, through a named type's spec.
// file is the decl's file for a package-derived spelling (opTyp.teFile):
// under it names resolve in package scope — use-site locals do not
// rebind a qualified `pkg.T` the decl wrote.
func (c *compiler) elemTypExpr(te ast.Expr, file *syntax.File, depth int) ast.Expr {
	saved := c.pkgScopeTyp
	c.pkgScopeTyp = file
	defer func() { c.pkgScopeTyp = saved }()
	switch t := c.unfoldTypExpr(te, depth).(type) {
	case *ast.ArrayType:
		return t.Elt
	case *ast.MapType:
		return t.Value
	case *ast.StarExpr:
		// indexing a pointer to array dereferences it once — `pa[i]`
		// is `(*pa)[i]`; a second star stays unindexed.
		if a, ok := c.unfoldTypExpr(t.X, depth-1).(*ast.ArrayType); ok {
			return a.Elt
		}
	case *ast.Ident:
		// s[i] on a string operand yields a byte. A shadowed
		// `string` never reaches here — unfoldTypExpr already
		// reduced the name through its spec.
		if t.Name == "string" {
			return &ast.Ident{Name: "byte"}
		}
	}
	return nil
}

// chanElemTypExpr resolves the element type of a receive operand's
// channel type, through a named type's spec. file scopes the unfold
// like elemTypExpr's.
func (c *compiler) chanElemTypExpr(te ast.Expr, file *syntax.File, depth int) ast.Expr {
	if t, ok := c.unfoldScopedTypExpr(te, file, depth).(*ast.ChanType); ok {
		return t.Value
	}
	return nil
}

// starBaseTypExpr resolves the base type of a deref operand's pointer
// type, through a named type's spec. file scopes the unfold like
// elemTypExpr's.
func (c *compiler) starBaseTypExpr(te ast.Expr, file *syntax.File, depth int) ast.Expr {
	if t, ok := c.unfoldScopedTypExpr(te, file, depth).(*ast.StarExpr); ok {
		return t.X
	}
	return nil
}

// structFieldTypExpr is fieldTypExpr that also sees through a pointer
// to the struct and accepts an anonymous struct type (direct fields
// only for the latter).
func (c *compiler) structFieldTypExpr(base ast.Expr, file *syntax.File, name string) (ast.Expr, *syntax.File) {
	if base == nil {
		return nil, nil
	}
	if st, isPtr := ast.Unparen(base).(*ast.StarExpr); isPtr {
		base = st.X
	}
	if te, tf := c.fieldTypExpr(base, file, name, 4); te != nil {
		return te, tf
	}
	st, ok := c.unfoldTypExpr(base, 8).(*ast.StructType)
	if !ok || st.Fields == nil {
		return nil, nil
	}
	for _, f := range st.Fields.List {
		for _, n := range f.Names {
			if n.Name == name {
				// an anonymous struct's field types spell where the
				// struct type did.
				return f.Type, file
			}
		}
	}
	return nil, nil
}

// fieldTypExpr reports a named field's declared type expression and
// the file that declaring spec lives in — the scope the field type's
// names resolve under. file is where te itself was spelled (nil for
// the use site's scope): a name written in a package decl resolves in
// package scope, so a use-site local of the same name cannot steal
// it. A promoted field carries its own spec's file, not the outer
// type's.
func (c *compiler) fieldTypExpr(te ast.Expr, file *syntax.File, sel string, depth int) (ast.Expr, *syntax.File) {
	if depth <= 0 {
		return nil, nil
	}
	var ts *ast.TypeSpec
	if file != nil {
		// spelled in a package file — resolve in package scope
		// (locals and universe shadows belong to the use site).
		if id, ok := ast.Unparen(te).(*ast.Ident); ok {
			ts = pkgTypeSpec(c.pkg, id.Name)
		}
	} else {
		ts = c.typeSpecOf(te)
	}
	if ts == nil {
		return nil, nil
	}
	st, ok := ast.Unparen(ts.Type).(*ast.StructType)
	if !ok {
		return nil, nil
	}
	// the file deeper names were spelled in: a package spec's own
	// file; a local decl's names live in the use site's scope.
	var specFile *syntax.File
	if file != nil {
		specFile = specFileOf(c.pkg, ts.Pos())
	} else if id, ok := ast.Unparen(te).(*ast.Ident); ok && pkgTypeSpec(c.pkg, id.Name) == ts {
		specFile = specFileOf(c.pkg, ts.Pos())
	}
	// direct fields win over promoted ones regardless of declaration
	// order — Go's shallower-depth rule. A first pass over named
	// fields, then the embeds; the other order lets a promoted field
	// shadow a direct one, which gc rejects in the opposite direction.
	for _, f := range st.Fields.List {
		for _, n := range f.Names {
			if n.Name == sel {
				return f.Type, specFile
			}
		}
	}
	var promoted ast.Expr
	var promotedFile *syntax.File
	for _, f := range st.Fields.List {
		if len(f.Names) != 0 {
			continue
		}
		// an embedded field promotes its own fields; `*T` embeds
		// promote like `T` (a parens/star wrapper is not a selector).
		emb := ast.Unparen(f.Type)
		if s, ok := emb.(*ast.StarExpr); ok {
			emb = ast.Unparen(s.X)
		}
		t, tf := c.fieldTypExpr(emb, specFile, sel, depth-1)
		if t == nil {
			continue
		}
		if promoted != nil {
			// two same-depth promotions — gc rejects the selector
			// itself as ambiguous, so the operand is opaque.
			return nil, nil
		}
		promoted, promotedFile = t, tf
	}
	return promoted, promotedFile
}

// namedTypID is a named type's compile-time identity: two operand types
// with different ids are different named types, which gc never assigns
// to each other (both named — the comparison is a compile error).
type namedTypID struct {
	id   any    // comparable identity: *ast.TypeSpec or a string
	name string // source spelling for the trap message
}

// namedIdentOf resolves a type expression to a named type's identity:
// a local or package-level declared type (the spec pointer — two
// distinct `type Tag string` decls never alias), an alias resolves to
// its target, a qualified `pkg.T` to "path.T", and a predeclared type to
// its canonical name (byte→uint8, rune→int32 — the same type in gc).
// Type parameters, interface types, and unnamed forms report none.
func (c *compiler) namedIdentOf(te ast.Expr) (namedTypID, bool) {
	if c.namedDepth >= 32 {
		return namedTypID{}, false // `type A = B; type B = A`
	}
	c.namedDepth++
	defer func() { c.namedDepth-- }()
	switch t := ast.Unparen(te).(type) {
	case *ast.Ident:
		if t.NamePos == token.NoPos && predeclaredTypeNames[t.Name] {
			// a synthesized predeclared name — `int` for a range
			// index, `rune` for a string element, `bool` for
			// comma-ok — means the builtin itself: a decl like
			// `type int uint8` cannot rename it. `any`/`error` stay
			// unnamed — interface types report none.
			if t.Name == "any" || t.Name == "error" {
				return namedTypID{}, false
			}
			return namedTypID{id: "predecl:" + runtime.CanonicalBasicName(t.Name), name: t.Name}, true
		}
		info, found := c.resolveName(t.Name)
		if !found || !info.isType || info.iface {
			return namedTypID{}, false
		}
		if info.td != nil {
			return namedTypID{}, false // a bound type parameter — opaque
		}
		if info.tspec != nil {
			if info.tspec.Assign.IsValid() {
				return c.namedIdentOf(info.tspec.Type) // alias — the target's identity
			}
			if c.ifaceShape(c.unfoldTypExpr(t, 8), 8) {
				// `type W pkg.Iface` — info.iface only follows names
				// within this package.
				return namedTypID{}, false
			}
			return namedTypID{id: info.tspec, name: t.Name}, true
		}
		// predeclared named types: byte and rune canonicalize to their
		// underlying types — they are the same type for assignability.
		return namedTypID{id: "predecl:" + runtime.CanonicalBasicName(t.Name), name: t.Name}, true
	case *ast.SelectorExpr:
		id, ok := t.X.(*ast.Ident)
		if !ok {
			return namedTypID{}, false
		}
		ref, isPkg := c.importRef(id.Name)
		if !isPkg {
			return namedTypID{}, false
		}
		if c.selIsIface(ref, t.Sel.Name) {
			// an interface operand compares dynamically — `rc ==
			// NoBody` is legal gc regardless of the other side.
			return namedTypID{}, false
		}
		name := id.Name
		if _, synth := c.synthImports[id.Name]; synth {
			// a minted qualifier has no source spelling — the
			// package clause's name is what gc prints.
			name = c.pkgDispName(ref)
		}
		f := c.selMember(ref, t.Sel.Name).Val
		if f != nil && f.spec != nil && f.spec.Assign.IsValid() {
			// `type A = T` in a source package is T itself, read in the
			// declaring file's scope; gc still prints the alias.
			te := c.scopeSpecType(f.pkg, specFileOf(f.pkg, f.spec.Pos()), f.spec.Type)
			if id, isIdent := ast.Unparen(te).(*ast.Ident); isIdent && f.pkg != c.pkg {
				// scoping leaves only predeclared names unqualified;
				// without a position a local `type int` cannot shadow it.
				te = &ast.Ident{Name: id.Name}
			}
			target, ok := c.namedIdentOf(te)
			return namedTypID{id: target.id, name: name + "." + t.Sel.Name}, ok
		}
		if f != nil && f.td != nil && f.td.Name != "" {
			// the materialized member typedef is the canonical
			// descriptor — a bound `type A = B` member interned to
			// its target (os.FileMode -> io/fs's FileMode td) carries
			// the target's package, so the alias compares identical
			// to the spelled target like gc.
			if strings.Contains(f.td.Name, ".") {
				// a bound typedef that spells its own qualified
				// target ("io/fs.FileMode") is canonical already.
				return namedTypID{id: f.td.Name, name: name + "." + t.Sel.Name}, true
			}
			if f.td.Pkg != nil {
				return namedTypID{id: f.td.Pkg.Path + "." + f.td.Name, name: name + "." + t.Sel.Name}, true
			}
		}
		return namedTypID{id: ref.Path + "." + t.Sel.Name, name: name + "." + t.Sel.Name}, true
	case *ast.StarExpr:
		// a pointer's identity wraps its base's — `i == &d` reads
		// as int vs *D, `&d == &e` as *D vs *E. Other composite
		// forms stay unnamed, keeping the gate conservative.
		inner, ok := c.namedIdentOf(t.X)
		if !ok {
			return namedTypID{}, false
		}
		return namedTypID{id: ptrTypID{elem: inner.id}, name: "*" + inner.name}, true
	}
	return namedTypID{}, false
}

// ptrTypID is the compile-time identity of a pointer to a named type:
// *D and *E are distinct types to gc even when D and E share an
// underlying, so the element's identity is part of the pointer's.
type ptrTypID struct {
	elem any
}

// nilableTypExpr reports whether a resolved type expression denotes a
// type a `nil` comparison can lawfully answer — pointer, slice, map,
// channel, func, or interface — through named-type specs.
func (c *compiler) nilableTypExpr(te ast.Expr) (nilable, resolved bool) {
	switch t := c.unfoldTypExpr(te, 4).(type) {
	case *ast.StarExpr, *ast.MapType, *ast.ChanType, *ast.FuncType, *ast.InterfaceType:
		return true, true
	case *ast.Ellipsis:
		return true, true // a variadic parameter's type is a slice
	case *ast.ArrayType:
		return t.Len == nil, true // a slice
	case *ast.Ident:
		return t.Name == "error" || t.Name == "any", true
	case *ast.SelectorExpr:
		// a qualified name resolves when the member is knowable —
		// `time.Duration` proves non-nilable so `d == nil` traps like
		// gc's reject, while an interface (`io.Reader`) keeps the
		// lawful dynamic compare. An unresolved name reports
		// unresolved: the caller defers the nil check to run time
		// instead of guessing nilable.
		if ref, name, ok := c.selTypRef(t); ok {
			if n, ok := c.selNilable(ref, name); ok {
				return n, true
			}
		}
		return true, false
	}
	return false, true
}

// noteDeclTyp records a value spec's type on the name's binding for the
// operand-assignability gate: the written type wins (`var x T`), an
// inferred decl (`var x = e`, `x := e`) takes the initializer's static
// type when the expression spells one (`x := 5` is int like gc), and an
// untyped const keeps no type — it adopts like a literal.
// noteDeclTyp records a declared name's type. preCV is the const
// initializer folded BEFORE the binding installed — `const K = K + 1`
// resolves the initializer's names in the enclosing scope, so callers
// fold the rhs ahead of bindLocal and pass the result here.
func (c *compiler) noteDeclTyp(name string, effType ast.Expr, isConst bool, rhs ast.Expr, preCV constant.Value) {
	if isConst {
		c.fs.noteConstDecl(name)
		if preCV != nil {
			c.fs.noteConstVal(name, preCV)
		}
	}
	te := effType
	var teFile *syntax.File
	if te == nil && rhs != nil {
		t := c.staticOpTyp(rhs)
		te = t.te
		teFile = t.teFile
		if te == nil && !isConst {
			if t.untyped {
				// an untyped constant binds its default type at
				// the decl, like gc — `x := 1 + 2` is int, `y :=
				// c` follows c's kind (opTyp.dte).
				te = t.dte
			}
			if te == nil && t.deferred {
				// `var y = p.C` inherits the deferral: reads of y
				// report the same question, asked about p.C.
				dx := t.dexpr
				if dx == nil {
					dx = rhs
				}
				c.fs.noteDeferTyp(name, dx)
				return
			}
			if te == nil {
				// an interface-typed initializer spells no operand
				// type for the gate but still declares one — `var
				// i = I(v)` binds i as I, so `var j = i` inherits
				// I instead of interface{}.
				te, teFile = c.inferredBindTyp(1, []ast.Expr{rhs}, 0)
				if t.iface {
					c.fs.markIface(name)
				}
			}
		}
		if te == nil && isConst && t.untyped {
			c.fs.noteUntypedConst(name, t.dte)
			return
		}
	}
	if te != nil {
		c.fs.noteDeclTyp(name, c.declTypCanon(te), teFile)
		return
	}
	if !isConst {
		shape := fmt.Sprintf("%T", rhs)
		if ce, ok := rhs.(*ast.CallExpr); ok {
			shape = fmt.Sprintf("call:%T", ast.Unparen(ce.Fun))
		}
		spike.NoteBoxReason("bindmiss:" + shape)
	}
	if isConst {
		c.fs.noteUntypedConst(name, nil)
	}
}

// staticTyp pushes the declared type the operand of an assertion is
// bound under — Go's "main.I" in "interface conversion: main.I is main.T,
// not io.Writer". A bare identifier carries its cell's declared typedef;
// conversions T(v) spell T; a single-result call on a func literal
// (`func() S {…}()`) spells its declared result. Anything else — and
// untyped cells — yields NIL and the panic falls back to "interface {}".
func (c *compiler) staticTyp(e ast.Expr) {
	switch x := e.(type) {
	case *ast.ParenExpr:
		c.staticTyp(x.X)
		return
	case *ast.CallExpr:
		switch {
		case c.conversionCall(x):
			// T(v).(U) — the operand's static type is the conversion's
			// target type.
			c.typeExpr(x.Fun)
			return
		default:
			if lit, ok := x.Fun.(*ast.FuncLit); ok {
				rs := lit.Type.Results
				if rs != nil && len(rs.List) == 1 && len(rs.List[0].Names) <= 1 {
					// (func() S {…})().(T) — the call's static type is
					// the literal's declared result.
					c.typeExpr(rs.List[0].Type)
					return
				}
			}
		}
		c.emit(bytecode.OpNil, 0, 0, e.Pos())
		return
	}
	id, ok := e.(*ast.Ident)
	if !ok {
		c.emit(bytecode.OpNil, 0, 0, e.Pos())
		return
	}
	isUp, idx, found := c.fs.find(id.Name)
	switch {
	case !found:
		if _, bound := c.binds[id.Name]; bound {
			c.emit(bytecode.OpNil, 0, 0, id.Pos())
			return
		}
		c.emit(bytecode.OpGlobalTyp, c.nameIdx(id.Name), 0, id.Pos())
	default:
		if b := c.fs.lookupBinding(id.Name); b != nil && b.declDefer != nil && b.declTyp == nil {
			// a deferred bind site (range/recv/multi-result markers)
			// stamps no cell typedef — resolve the marker expr at
			// run time instead of answering NIL.
			c.emit(bytecode.OpDeferredValueTyp, c.exprSite(b.declDefer, id.Pos()), 0, id.Pos())
			return
		}
		if !isUp {
			c.emit(bytecode.OpLocalTyp, idx, 0, id.Pos())
		} else {
			c.emit(bytecode.OpUpvalTyp, idx, 0, id.Pos())
		}
	}
}

// argHint returns one argument's static-typedef recipe — the CallSite
// form of staticTyp (P4-4a): the VM resolves it against the calling
// frame when generic inference actually asks, instead of evaluating
// operand ops per call.
func (c *compiler) argHint(e ast.Expr) bytecode.ArgHint {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return c.argHint(x.X)
	case *ast.CallExpr:
		switch {
		case c.conversionCall(x):
			// T(v) — the static type is the conversion's target,
			// spelled as a deferred type site (covers every typeExpr
			// shape, not just single-const ones).
			return bytecode.ArgHint{Kind: bytecode.HintDeferredTyp, A: int32(c.exprSite(x.Fun, e.Pos()))}
		default:
			if lit, ok := x.Fun.(*ast.FuncLit); ok {
				rs := lit.Type.Results
				if rs != nil && len(rs.List) == 1 && len(rs.List[0].Names) <= 1 {
					return bytecode.ArgHint{Kind: bytecode.HintDeferredTyp, A: int32(c.exprSite(rs.List[0].Type, e.Pos()))}
				}
			}
			// a declared callee's single result type is the argument's
			// static type — `MyBuf(makeBuffer())` sees bytes.Buffer.
			return c.opTypHint(c.withIface(c.callOpTyp(x)), e.Pos())
		}
	case *ast.CompositeLit:
		// T{...} — the static type is the literal's own type, the same
		// recipe a conversion T(v) spells.
		if x.Type != nil {
			return bytecode.ArgHint{Kind: bytecode.HintDeferredTyp, A: int32(c.exprSite(x.Type, e.Pos()))}
		}
		return bytecode.ArgHint{Kind: bytecode.HintNil}
	}
	id, ok := e.(*ast.Ident)
	if !ok {
		// the value of a field, an element or a pointee carries its own
		// type unless that type is an interface
		ot := c.ifaceOpTyp(e)
		if !ot.iface {
			return bytecode.ArgHint{Kind: bytecode.HintNil}
		}
		return c.opTypHint(ot, e.Pos())
	}
	isUp, idx, found := c.fs.find(id.Name)
	switch {
	case !found:
		if _, bound := c.binds[id.Name]; bound {
			return bytecode.ArgHint{Kind: bytecode.HintNil}
		}
		return bytecode.ArgHint{Kind: bytecode.HintGlobalTyp, A: int32(c.nameIdx(id.Name))}
	default:
		if b := c.fs.lookupBinding(id.Name); b != nil && b.declDefer != nil && b.declTyp == nil {
			// a deferred bind site stamps no cell typedef — resolve
			// the marker expr at run time instead of answering NIL.
			return bytecode.ArgHint{Kind: bytecode.HintDeferredValueTyp, A: int32(c.exprSite(b.declDefer, id.Pos()))}
		}
		if b := c.fs.lookupBinding(id.Name); b != nil &&
			(b.ifaceVar && b.declTypFile != nil || mintedSel(b.declTyp) && c.isIfaceTyp(b.declTyp, nil)) {
			// `v, err := f()` stamps no cell: the callee's signature
			// spells the interface.
			return bytecode.ArgHint{Kind: bytecode.HintDeferredTyp, A: int32(c.exprSiteAt(b.declTyp, b.declTypFile, id.Pos()))}
		}
		if !isUp {
			return bytecode.ArgHint{Kind: bytecode.HintLocalTyp, A: int32(idx)}
		}
		return bytecode.ArgHint{Kind: bytecode.HintUpvalTyp, A: int32(idx)}
	}
}

// opTypHint is argHint for an argument whose static type is ot.
func (c *compiler) opTypHint(ot opTyp, pos token.Pos) bytecode.ArgHint {
	te, file := ot.te, ot.teFile
	if ot.iface {
		te, file = ot.ifaceTe, ot.ifaceFile
	}
	if te == nil {
		return bytecode.ArgHint{Kind: bytecode.HintNil}
	}
	return bytecode.ArgHint{Kind: bytecode.HintDeferredTyp, A: int32(c.exprSiteAt(te, file, pos))}
}

// mintedSel reports whether e is a type that scopeSpecType qualified, whose
// qualifier has no source position. It means the same type in every scope.
func mintedSel(e ast.Expr) bool {
	sel, ok := ast.Unparen(e).(*ast.SelectorExpr)
	return ok && !sel.X.Pos().IsValid()
}

// selTypRef resolves a `pkg.Name` expression to its import reference
// and member name — ok=false when e isn't a package-qualified
// selector (a nested selector or a non-package qualifier can't name a
// package member).
func (c *compiler) selTypRef(e ast.Expr) (*runtime.ImportRef, string, bool) {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok {
		return nil, "", false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return nil, "", false
	}
	ref, isPkg := c.importRef(id.Name)
	if !isPkg {
		return nil, "", false
	}
	return ref, sel.Sel.Name, true
}

// isTypeName reports whether name resolves to a type: a type parameter, a
// local `type` decl, a package-level type decl, or a predeclared type —
// unless a nearer variable shadows it.
func (c *compiler) isTypeName(name string) bool {
	info, found := c.resolveName(name)
	return found && info.isType
}

// DeferFacts, when set, makes every indexed-fact query answer Deferred:
// questions the compiler would answer under AllowIndex fall through to
// the CallSite paths that resolve at run time — the M4-7b test knob
// previewing IndexedOnly emission.
var DeferFacts bool

// askIndexed is the one indexed-fact query in this package. It asks the
// import question under AllowIndex and — under DeferFacts — downgrades
// Found to Deferred so callers take the same fallbacks IndexedOnly
// will give them.
// askIndexed is the one indexed-fact query in this package. It asks the
// index under AllowIndex — under strict lazy compilation ([FuncStrict]
// and friends) it asks under IndexedOnly instead, so a package not yet
// indexed comes back Deferred with no Val and compilation never
// triggers an indexing build.
func (c *compiler) askIndexed(ref *runtime.ImportRef) semantics.Result[*runtime.Package] {
	if c.strictLazy {
		return source.PackageAtIndexed(ref, semantics.IndexedOnly)
	}
	res := source.PackageAtIndexed(ref, semantics.AllowIndex)
	if DeferFacts && res.Kind == semantics.Found {
		// downgrade but keep Val: callers answering an out-of-band
		// question (selMember) still read the materialized package,
		// while emission paths treating !Found as "not decidable"
		// take their CallSite fallbacks.
		res.Kind = semantics.Deferred
	}
	return res
}
