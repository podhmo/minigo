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
	"go/ast"
	"go/constant"
	"go/token"
	"slices"
	"strconv"
	"strings"

	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/syntax"
)

func (c *compiler) getRef(name string, pos token.Pos) {
	c.getRefMode(name, pos, false)
}

func (c *compiler) getRefMode(name string, pos token.Pos, qualifier bool) {
	isUp, idx, ok := c.fs.find(name)
	switch {
	case !ok:
		// compile-time bindings from generic instantiation (type param -> TypeDef)
		if bv, bound := c.binds[name]; bound {
			c.emit(bytecode.OpConst, c.constIdx(bv), 0, pos)
			return
		}
		b := 0
		if qualifier {
			b = bytecode.GlobalImportQualifier
		}
		c.emit(bytecode.OpGlobal, c.nameIdx(name), b, pos)
	case !isUp:
		if c.iotaVal >= 0 && idx == c.fs.iota {
			c.emit(bytecode.OpConst, c.constIdx(&runtime.UConst{V: constant.MakeInt64(int64(c.iotaVal))}), 0, pos)
			return
		}
		c.emit(bytecode.OpLocal, idx, 0, pos)
	default:
		c.emit(bytecode.OpUpval, idx, 0, pos)
	}
}

// declared reports whether name resolves through a declaration rather
// than a builtin — a local/upval from fscope, a generic instantiation
// binding, a package-level decl in the index, or a predeclared type —
// so `const true = 31` shadows the predeclared literal.
func (c *compiler) declared(name string) bool {
	_, found := c.resolveName(name)
	return found
}

func (c *compiler) setRef(name string, pos token.Pos) {
	isUp, idx, ok := c.fs.find(name)
	switch {
	case !ok:
		c.emit(bytecode.OpSetGlobal, c.nameIdx(name), 0, pos)
	case !isUp:
		c.emit(bytecode.OpSetLocal, idx, 0, pos)
	default:
		c.emit(bytecode.OpSetUpval, idx, 0, pos)
	}
}

func (c *compiler) refRef(name string, pos token.Pos) {
	isUp, idx, ok := c.fs.find(name)
	switch {
	case !ok:
		c.emit(bytecode.OpGlobalRef, c.nameIdx(name), 0, pos)
	case !isUp:
		// `&x` — the ref itself is the produced value: publishable, so
		// B=1 like any ref a store or select may retain. A pooled cell
		// it resolves to flags the frame leaked; a transient B=0 ref
		// would return an unflagged pooled cell that freeFrame reuses.
		c.emit(bytecode.OpLocalRef, idx, 1, pos)
		c.fs.box(idx, "ref")
	default:
		c.emit(bytecode.OpUpvalRef, idx, 0, pos)
		// the upvalue's cell lives in the declaring frame — box the
		// owner's slot there (the capture already did, but a bare
		// capture lookup may not have run yet).
		c.fs.boxName(name, "ref")
	}
}

func newGlobalFlags(isConst bool, vs *ast.ValueSpec, d *index.Decl) int {
	if isConst {
		return bytecode.NewGlobalReadOnly
	}
	// A //go:embed declaration has no source initializer, but compile
	// synthesizes one; it must overwrite preinitialized zero storage like
	// any other initializer.
	if len(vs.Values) == 0 && embedPatterns(d.Gen, vs) == nil {
		return bytecode.NewGlobalNoInit
	}
	return 0
}

// valueSpec emits a whole var/const spec: all of its names are bound.
// Vars become package cells (OpNewGlobal); consts read-only cells
// (NewGlobalReadOnly) so a later `k = v` store traps like Go.
func (c *compiler) valueSpec(vs *ast.ValueSpec, d *index.Decl) {
	isConst := d.Kind == index.ConstDecl
	flags := newGlobalFlags(isConst, vs, d)
	bind := func(name *ast.Ident) {
		c.emit(bytecode.OpNewGlobal, c.nameIdx(name.Name), flags, name.Pos())
	}
	vals := vs.Values
	effType := vs.Type
	if isConst && len(vals) == 0 {
		// the empty spec repeats the previous values AND their type —
		// `B` under `A T = e` binds `B T = e`.
		vals = d.Inherited
		effType = d.InheritedType
	}
	// `var x T` at package level gets the same declared-type coerce as a
	// local: zero values materialize (var s Sq -> Struct), typed nils too.
	coerceVar := func(name *ast.Ident) {
		if isConst || vs.Type == nil {
			return
		}
		c.typeExpr(vs.Type)
		c.emit(bytecode.OpCoerceGlobal, c.nameIdx(name.Name), 0, name.Pos())
	}
	// A typed decl coerces its value on the stack before binding — consts
	// are stored as plain globals OpCoerceGlobal cannot reach, and a var
	// would otherwise materialize an untyped-constant value at bind time,
	// losing `var r MyRune = 'a'`-style direct conversion to the decl.
	coerceTop := func() {
		if effType == nil {
			return
		}
		c.typeExpr(effType)
		c.emit(bytecode.OpCoerceTop, 0, 0, vs.Pos())
	}
	switch {
	case !isConst && len(vals) == 0 && len(vs.Names) == 1 && vs.Type != nil && embedPatterns(d.Gen, vs) != nil:
		// `//go:embed pat...` on `var x T`: the hidden embed builtin
		// reads the matched files from the package directory and
		// builds the string, []byte or embed.FS value.
		pats := embedPatterns(d.Gen, vs)
		c.expr(&ast.Ident{NamePos: vs.Pos(), Name: EmbedBuiltin})
		c.typeExpr(vs.Type)
		for _, pat := range pats {
			c.emit(bytecode.OpConst, c.constIdx(pat), 0, vs.Pos())
		}
		hints := make([]bytecode.ArgHint, len(pats)+1) // no static arg types
		c.emit3(bytecode.OpCall, len(pats)+1, 0, c.callSiteArgs(hints, vs.Pos()), vs.Pos())
		bind(vs.Names[0])
		coerceVar(vs.Names[0])
	case len(vals) == 0:
		for _, name := range vs.Names {
			c.emit(bytecode.OpNil, 0, 0, name.Pos())
			bind(name)
			coerceVar(name)
		}
	case len(vals) == 1 && len(vs.Names) > 1:
		// a two-name spec binds a comma-ok RHS — `var v, ok = m[k]`,
		// `= x.(T)`, `= <-ch` — like the := path; a plain call/unpack
		// RHS falls through to OpUnpack.
		if isConst || len(vs.Names) != 2 || !c.commaOkRhs(vals[0]) {
			if _, isCall := ast.Unparen(vals[0]).(*ast.CallExpr); isCall {
				// `var v, w = f()`: the result tuple unpacks into the
				// names — a legal spread, so the call must not append
				// OpRejectTuple.
				c.spreadTuple = true
			}
			c.expr(vals[0])
			c.spreadTuple = false
		}
		c.emit3(bytecode.OpUnpack, len(vs.Names), 0, 0, vs.Pos())
		for i := len(vs.Names) - 1; i >= 0; i-- {
			coerceTop()
			bind(vs.Names[i])
			coerceVar(vs.Names[i])
		}
	default:
		for i, name := range vs.Names {
			if hv, ok := c.pkg.HostVars[name.Name]; ok && !isConst {
				// a host-pinned var: the declared initializer never runs
				c.emit(bytecode.OpConst, c.constIdx(hv), 0, name.Pos())
			} else if isConst && effType != nil && c.typedConstExpr(effType, vals[i]) {
				bind(name)
				continue
			} else if isConst {
				c.constExpr(vals[i])
			} else {
				c.expr(vals[i])
			}
			coerceTop()
			bind(name)
			coerceVar(name)
		}
	}
	// An inferred `var x = e` carries its RHS's declared type like
	// `x := e` does: `var i = I(s)` binds an I-typed cell so `&i` is *I.
	if !isConst && vs.Type == nil {
		lhs := make([]ast.Expr, len(vs.Names))
		for i, name := range vs.Names {
			lhs[i] = name
		}
		c.stampVarTyps(lhs, vals)
	}
}

// EmbedBuiltin is the name of the builtin that compiled code calls to
// initialize a `//go:embed` var, as EmbedBuiltin(T, patterns...); the host
// must provide it. The trailing '#' makes the name unwritable in Go source,
// so a user declaration can never shadow it.
const EmbedBuiltin = "__minigo_embed__#"

// embedPatterns collects the `//go:embed` patterns on a var spec — from
// its own doc, or the GenDecl's for an unparenthesized `var x T`. Quoted
// patterns ("a b" or `a b`) keep their spaces. nil when there are none.
func embedPatterns(gen *ast.GenDecl, vs *ast.ValueSpec) []string {
	var groups []*ast.CommentGroup
	if vs.Doc != nil {
		groups = append(groups, vs.Doc)
	}
	if gen != nil && gen.Doc != nil && !gen.Lparen.IsValid() {
		groups = append(groups, gen.Doc)
	}
	var out []string
	for _, g := range groups {
		for _, cm := range g.List {
			rest, ok := strings.CutPrefix(cm.Text, "//go:embed")
			if !ok || (rest != "" && rest[0] != ' ' && rest[0] != '\t') {
				continue
			}
			out = append(out, splitEmbedPatterns(rest)...)
		}
	}
	return out
}

// splitEmbedPatterns splits a directive's argument list on spaces,
// honoring Go-quoted ("...") and raw (`...`) patterns.
func splitEmbedPatterns(s string) []string {
	var out []string
	for {
		s = strings.TrimLeft(s, " \t")
		if s == "" {
			return out
		}
		if q := s[0]; q == '"' || q == '`' {
			if pre, err := strconv.QuotedPrefix(s); err == nil {
				if u, err := strconv.Unquote(pre); err == nil {
					out = append(out, u)
				}
				s = s[len(pre):]
				continue
			}
		}
		i := strings.IndexAny(s, " \t")
		if i < 0 {
			return append(out, s)
		}
		out = append(out, s[:i])
		s = s[i:]
	}
}

func (c *compiler) bindLocal(name string, pos token.Pos, isConst bool) int {
	if name == "_" {
		c.emit(bytecode.OpPop, 0, 0, pos)
		return -1
	}
	slot := c.fs.declare(name, pos)
	readonly := 0
	if isConst {
		readonly = 1
	}
	c.emit(bytecode.OpNewLocal, slot, readonly, pos)
	return slot
}

// localTypeDecl binds a `type` declaration inside a function body: the
// typedef is a compile-time const pushed as the local's value, so name
// resolution, composite literals, conversions and asserts all see it.
// Local types carry no methods (Go forbids methods on them anyway).
func (c *compiler) localTypeDecl(ts *ast.TypeSpec) {
	td := &runtime.TypeDef{
		Pkg: c.pkg, File: c.file, Name: ts.Name.Name,
		Spec: ts, Anon: ts.Type, Binds: c.binds, Local: true,
	}
	// the decl's `·gen` index was assigned at index time — functions
	// compile lazily in call order, which is not source order.
	if !ts.Assign.IsValid() && c.pkg != nil && c.pkg.Index != nil {
		td.Gen = runtime.ConcreteIndex(c.pkg.Index).LocalGen(ts)
	}
	if ts.TypeParams != nil {
		for _, tp := range ts.TypeParams.List {
			for _, n := range tp.Names {
				td.TParams = append(td.TParams, n.Name)
				td.TConstraints = append(td.TConstraints, tp.Type)
			}
		}
	}
	// `type E error` declares an interface-based named type too: the
	// ident resolves in this scope, so a shadowed `type error = int`
	// decl is not mistaken for the builtin.
	isIface := c.isIfaceTypeExpr(ts.Type)
	td.IfaceBase = isIface
	runtime.SetTypeShape(td, ts.Type)
	if ts.Assign.IsValid() {
		td.Kind = runtime.KindAlias
	}
	td.LocalTypes = c.fs.localTypeDefs()
	if td.LocalTypes == nil {
		td.LocalTypes = map[string]*runtime.TypeDef{}
	}
	td.LocalTypes[td.Name] = td // it may refer to itself
	slot := c.fs.declare(ts.Name.Name, ts.Pos())
	c.fs.recordType(ts.Name.Name, ts, td, isIface)
	c.emit(bytecode.OpConst, c.constIdx(td), 0, ts.Pos())
	// array lengths inside the local decl may name a function-local
	// const — fold them in this scope, like a local var's `[n]T`;
	// runtime.arrayLen resolves only package-scoped const names.
	c.emitLenFolds(ts.Type)
	// gc treats every function-local type declared inside a generic
	// function as implicitly parameterized by the enclosing type
	// arguments: `type X int` in F[T] is a different X per F[T]'s
	// instantiation. OpLocalType clones the decl typedef with the
	// resolved outer args at run time.
	c.emit(bytecode.OpLocalType, 0, 0, ts.Pos())
	c.emit(bytecode.OpNewLocal, slot, 0, ts.Pos())
}

// assign handles =, :=, and compound ops.
func (c *compiler) assign(st *ast.AssignStmt) {
	if c.wordStore(st) {
		return
	}
	c.noteViewKept(st)
	isDefine := st.Tok == token.DEFINE
	simple := st.Tok == token.ASSIGN || isDefine

	if !simple {
		if len(st.Lhs) != 1 || len(st.Rhs) != 1 {
			c.trap(st.Pos(), "compound assignment requires single operands")
			return
		}
		op, ok := binOpOf(st.Tok)
		if !ok {
			c.trapCode(st.Pos(), runtime.TrapCodeUnsupported, "unsupported assign op %s", st.Tok)
			return
		}
		target := ast.Unparen(st.Lhs[0])
		if !storageShape(target, false) {
			c.trapCode(st.Pos(), runtime.TrapCodeUnsupported, "compound assignment on %T is not supported", target)
			return
		}
		// `x op= y` reads x's value when the RHS evaluates, not at
		// ref time: ref, rhs, then read+op+store. The ref resolves
		// to the variable's live storage, so a RHS that replaces
		// the variable lands the result there.
		lhs, rhs := c.assignOperands([]ast.Expr{target}, st.Rhs)
		if slot, ok := c.localTarget(lhs[0]); ok {
			// a local variable needs no ref: nothing can replace it
			if runsCode(rhs[0]) {
				c.expr(rhs[0])
				c.emit(bytecode.OpLocal, slot, 0, target.Pos())
				c.emit(bytecode.OpSwap, 0, 0, target.Pos())
			} else {
				c.emit(bytecode.OpLocal, slot, 0, target.Pos())
				c.expr(rhs[0])
			}
			c.emit(bytecode.OpBinary, int(op), 0, st.Pos())
			c.emit(bytecode.OpSetLocal, slot, 0, st.Pos())
			return
		}
		c.refTarget(lhs[0], false, false)
		c.expr(rhs[0])
		c.emit(bytecode.OpSwap, 0, 0, target.Pos())
		c.emit(bytecode.OpDup, 0, 0, target.Pos())
		c.emitDerefSite(target.Pos())
		c.emit(bytecode.OpRot3, 0, 0, target.Pos())
		c.emit(bytecode.OpBinary, int(op), 0, st.Pos())
		c.emit(bytecode.OpSetRefs, 1, 0, st.Pos())
		return
	}

	var binds []ast.Expr
	if isDefine {
		binds = c.newBinds(st.Lhs)
	}
	n := len(st.Lhs)
	// Go assigns in two phases: index/pointer/selector operands on the
	// left resolve before any store (`x[i], i = 100, 1` binds x[i] through
	// the old i), then stores land left-to-right. The calls on both sides
	// run before either phase (assignOperands).
	// Push each target's reference first so `=` keeps that order; `:=`
	// only allows identifier targets, so it keeps the value-stack path.
	useRefs := !isDefine
	rhs := st.Rhs
	if useRefs {
		// multi-assign pins deref/index operands like gc's ascompatee
		// save pass — `p, *p = fp()` binds *p through the old p; a
		// single `*p = f()` keeps the live-deref store (f reseating p
		// redirects the write, matching OAS).
		pin := len(st.Lhs) > 1
		var targets []ast.Expr
		targets, rhs = c.assignOperands(st.Lhs, st.Rhs)
		if len(targets) == 1 {
			if slot, ok := c.localTarget(targets[0]); ok {
				c.expr(rhs[0])
				c.emit(bytecode.OpSetLocal, slot, 0, st.Pos())
				return
			}
		}
		for _, l := range targets {
			c.refTarget(l, pin, false)
		}
	} else {
		rhs = c.valueList(rhs)
	}
	if len(st.Rhs) == 1 && n > 1 {
		// a two-target assign binds a comma-ok RHS — `v, ok := m[k]`,
		// `:= x.(T)`, `:= <-ch`; a plain call/unpack RHS falls through.
		if n == 2 && c.commaOkRhs(st.Rhs[0]) {
			c.emit3(bytecode.OpUnpack, 2, 0, 0, st.Pos())
			c.storeAll(st.Lhs, isDefine, useRefs, st.Pos())
			c.noteIfaceBinds(binds, st.Rhs)
			return
		}
		if _, isCall := ast.Unparen(st.Rhs[0]).(*ast.CallExpr); isCall {
			// `x, y := f()` / `= f()`: the result tuple unpacks into
			// the targets — a legal spread.
			c.spreadTuple = true
		}
		c.expr(rhs[0])
		c.spreadTuple = false
		c.emit3(bytecode.OpUnpack, n, 0, 0, st.Pos())
	} else {
		for _, r := range rhs {
			c.expr(r)
		}
	}
	c.storeAll(st.Lhs, isDefine, useRefs, st.Pos())
	c.noteIfaceBinds(binds, st.Rhs)
}

// localTarget returns the slot of the assignment target e when it is a
// variable of this function, which no evaluation of the right side changes
// for another.
func (c *compiler) localTarget(e ast.Expr) (slot int, ok bool) {
	id, isIdent := ast.Unparen(e).(*ast.Ident)
	if !isIdent || id.Name == "_" {
		return 0, false
	}
	isUp, slot, found := c.fs.find(id.Name)
	return slot, found && !isUp
}

// runsCode reports whether evaluating e may run other code, which may store
// to a variable: a call, or a receive that waits for another goroutine.
func runsCode(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			found = true
		case *ast.UnaryExpr:
			found = found || x.Op == token.ARROW
		}
		return !found
	})
	return found
}

// commaOkRhs emits the two-valued form of a comma-ok RHS — `m[k]`,
// `x.(T)`, or `<-ch` — for `v, ok = expr` / `var v, ok = expr`
// positions. Returns false for any other expression, which the caller
// then emits as a plain value (a nil .Type reports the usual
// ".(type) outside type switch" trap there).
func (c *compiler) commaOkRhs(e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.UnaryExpr:
		if x.Op != token.ARROW {
			return false
		}
		c.expr(x.X)
		c.emit(bytecode.OpRecvOK, 0, 0, x.Pos())
	case *ast.IndexExpr:
		for _, e := range c.valueList([]ast.Expr{x.X, x.Index}) {
			c.expr(e)
		}
		c.emit(bytecode.OpIndexOK, 0, 0, x.Lbrack)
	case *ast.TypeAssertExpr:
		if x.Type == nil {
			return false
		}
		c.expr(x.X)
		c.typeExpr(x.Type)
		c.emit(bytecode.OpAssertOK, 0, 0, x.Pos())
	default:
		return false
	}
	return true
}

// storeAll emits the phase-2 stores for an assignment: OpSetRefs when the
// refs were pushed (plain `=`), otherwise the per-target stack stores in
// reverse order (stack top = last value).
func (c *compiler) storeAll(lhs []ast.Expr, isDefine, useRefs bool, pos token.Pos) {
	if useRefs {
		c.emit(bytecode.OpSetRefs, len(lhs), 0, pos)
		return
	}
	for i := len(lhs) - 1; i >= 0; i-- {
		c.storeTarget(lhs[i], isDefine)
	}
}

// noteIfaceBinds marks names a `:=` binds to an interface-typed RHS
// (`any(x)`, `v.(I)`) so an interface-tag switch later picks strict
// pair equality. A multi-value RHS marks every bound name — `v, ok :=`
// forms keep the value slot's type on name[0].
// lhs is nil for a plain assignment, which declares nothing (see newBinds).
func (c *compiler) noteIfaceBinds(lhs, rhs []ast.Expr) {
	for i, l := range lhs {
		id, ok := l.(*ast.Ident)
		if !ok || id.Name == "_" {
			continue
		}
		r := rhs[0]
		if len(rhs) == len(lhs) {
			r = rhs[i]
		}
		if c.isIfaceExpr(r) {
			c.fs.markIface(id.Name)
		}
		// the assignability gate learns a `:=` name's type from its RHS:
		// `x := Duration(0)` compares like a declared Duration. The
		// second name of a comma-ok bind is always bool; a multi-result
		// call types each name from the callee's signature.
		if len(rhs) == len(lhs) {
			c.noteDeclTyp(id.Name, nil, false, rhs[i], nil)
		} else if len(rhs) == 1 && commaOkStatic(rhs[0]) {
			if i == 0 {
				c.noteDeclTyp(id.Name, nil, false, rhs[0], nil)
			} else {
				c.fs.noteDeclTyp(id.Name, &ast.Ident{Name: "bool"}, nil)
			}
		} else if len(rhs) == 1 {
			if t := c.nthResultOpTyp(rhs[0], i); t.te != nil || t.iface {
				if t.iface {
					c.fs.markIface(id.Name)
					t.te, t.teFile = t.ifaceTe, t.ifaceFile
				}
				c.fs.noteDeclTyp(id.Name, c.declTypCanon(t.te), t.teFile)
			} else if t.deferred {
				// `a, b := p.F()` where p is unindexed — the name's type
				// is the call's i-th declared result, a deferred fact.
				if src := c.deferOperandOf(rhs[0]); src != nil {
					c.fs.noteDeferTyp(id.Name, &ast.IndexExpr{X: src,
						Index: &ast.BasicLit{Kind: token.INT, Value: strconv.Itoa(i)}})
				}
			} else if i == 0 {
				c.noteDeclTyp(id.Name, nil, false, rhs[0], nil)
			}
		}
	}
	c.stampInferredTyps(lhs, rhs)
}

// newBinds is lhs of a `:=` with each name the current block already
// declares replaced by a blank: `:=` only assigns to such a name, so its
// type stays what its own declaration made it. Call it before the stores
// declare the new names.
func (c *compiler) newBinds(lhs []ast.Expr) []ast.Expr {
	out := slices.Clone(lhs)
	for i, l := range lhs {
		if id, ok := l.(*ast.Ident); ok && c.fs.inCurrentBlock(id.Name) {
			out[i] = &ast.Ident{Name: "_", NamePos: id.NamePos}
		}
	}
	return out
}

// commaOkStatic reports whether e is a comma-ok-producing expression
// (map index, type assert, channel receive): `v, ok := e` binds the
// second name to bool.
func commaOkStatic(e ast.Expr) bool {
	switch ast.Unparen(e).(type) {
	case *ast.IndexExpr, *ast.TypeAssertExpr:
		return true
	case *ast.UnaryExpr:
		return ast.Unparen(e).(*ast.UnaryExpr).Op == token.ARROW
	}
	return false
}

// stampInferredTyps gives each `:=` cell its declared type when the RHS
// spells one statically — a conversion, type assert, or composite
// literal — so a later store coerces like `var x T` (x = 300 keeps the
// int8 tag, x = otherNamed traps) and an interface-typed RHS keeps the
// cell's type loose instead of adopting the stored dynamic tag.
func (c *compiler) stampInferredTyps(lhs, rhs []ast.Expr) {
	c.stampBinds(lhs, rhs, bytecode.OpCoerce, bytecode.OpKeepTyp, func(id *ast.Ident) (int, bool) {
		b := c.fs.lookupBinding(id.Name)
		if b == nil || b.slot < 0 {
			return 0, false
		}
		return b.slot, true
	})
}

// stampVarTyps is stampInferredTyps for package-level `var x = e`
// specs: an inferred var carries its RHS's declared type like `x := e`
// does, so `var i = I(s)` binds an I-typed cell — `&i` builds *I and a
// field of type *I accepts it, where an untagged cell would hand back
// the contained concrete type.
func (c *compiler) stampVarTyps(lhs, rhs []ast.Expr) {
	c.stampBinds(lhs, rhs, bytecode.OpCoerceGlobal, bytecode.OpKeepGlobalTyp, func(id *ast.Ident) (int, bool) {
		return c.nameIdx(id.Name), true
	})
}

// stampBinds declares the type of each name lhs binds: coerce applies a type
// the RHS spells, keep the one its value carries (see keepTyp). operand is
// how both ops address the name's variable.
func (c *compiler) stampBinds(lhs, rhs []ast.Expr, coerce, keep bytecode.Op, operand func(*ast.Ident) (int, bool)) {
	for i, l := range lhs {
		id, ok := l.(*ast.Ident)
		if !ok || id.Name == "_" {
			continue
		}
		a, ok := operand(id)
		if !ok {
			continue
		}
		if t, file := c.inferredBindTyp(len(lhs), rhs, i); t != nil {
			c.typeExprAt(t, file)
			c.emit(coerce, a, 0, id.Pos())
			continue
		}
		r, res := rhs[0], i
		if len(rhs) == len(lhs) {
			r, res = rhs[i], 0
		}
		t := c.identOpTyp(id)
		if c.retyped(id.Name, t) {
			c.typeExprAt(t.te, t.teFile)
			c.emit(coerce, a, 0, id.Pos())
			continue
		}
		c.keepTyp(keep, a, t, r, res, id.Pos())
	}
}

// retyped reports whether a variable of the unnamed container type t may be
// assigned a value of a named one, which then takes the type of the
// variable: after `y := make([]int, 1); y = named`, y still is a []int.
func (c *compiler) retyped(name string, t opTyp) bool {
	if t.iface || t.untyped || t.te == nil {
		return false
	}
	switch ast.Unparen(t.te).(type) {
	case *ast.ArrayType, *ast.MapType, *ast.ChanType, *ast.FuncType:
	default:
		return false
	}
	if c.evalBody == nil {
		return true // a package variable, which is bound once
	}
	return c.reassignedNames()[name]
}

// reassignedNames returns the names that the function's body assigns
// something else than a longer or shorter version of themselves.
func (c *compiler) reassignedNames() map[string]bool {
	if c.reassigned != nil {
		return c.reassigned
	}
	c.reassigned = map[string]bool{}
	ast.Inspect(c.evalBody, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			for i, l := range x.Lhs {
				id, ok := ast.Unparen(l).(*ast.Ident)
				if !ok || len(x.Rhs) == len(x.Lhs) && x.Tok == token.ASSIGN && derivedFrom(x.Rhs[i], id.Name) {
					continue
				}
				if x.Tok == token.ASSIGN || len(x.Lhs) > 1 {
					c.reassigned[id.Name] = true
				}
			}
		case *ast.UnaryExpr:
			if id := rootIdent(x.X); id != nil && x.Op == token.AND {
				c.reassigned[id.Name] = true
			}
		}
		return true
	})
	return c.reassigned
}

// derivedFrom reports whether e is name, a slice of it or an append to it.
func derivedFrom(e ast.Expr, name string) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		return x.Name == name || x.Name == "nil"
	case *ast.SliceExpr:
		return derivedFrom(x.X, name)
	case *ast.CallExpr:
		f, ok := ast.Unparen(x.Fun).(*ast.Ident)
		return ok && f.Name == "append" && len(x.Args) > 0 && derivedFrom(x.Args[0], name)
	}
	return false
}

// keepTyp emits op, an OpKeepTyp, for a variable whose static type is t and
// whose value is result res of rhs. It emits nothing for a type the VM needs
// no help with (a basic or unnamed one) and for one that may be an interface.
func (c *compiler) keepTyp(op bytecode.Op, a int, t opTyp, rhs ast.Expr, res int, pos token.Pos) {
	if t.iface || t.untyped {
		return
	}
	if t.te == nil {
		// an opaque call or field: the signature of the callee, or the
		// field's declaration, decides at run time
		rhs = ast.Unparen(rhs)
		if c.keepElemTyp(op, a, rhs, res, pos) {
			return
		}
		if sel, ok := rhs.(*ast.SelectorExpr); ok {
			for i := len(c.ch.Code) - 1; i >= 0; i-- {
				if ins := &c.ch.Code[i]; ins.Op == bytecode.OpSelect && ins.Pos == sel.Sel.Pos() {
					ins.B = 1
					c.emit3(op, a, bytecode.KeepField, int(ins.C), pos)
					return
				}
			}
			return
		}
		call, ok := rhs.(*ast.CallExpr)
		if !ok {
			return
		}
		for i := len(c.ch.CallSites) - 1; i >= 0; i-- {
			if s := c.ch.CallSites[i]; (s.Pos == call.Lparen || s.Pos == call.Pos()) && s.Sym < 0 && s.Expr == nil {
				s.KeepFn = true
				c.emit3(op, a, res+1, i, pos)
				return
			}
		}
		return
	}
	te := ast.Unparen(t.te)
	switch te.(type) {
	case *ast.Ident, *ast.SelectorExpr, *ast.IndexExpr, *ast.IndexListExpr:
	default:
		return // no named type
	}
	switch c.unfoldScopedTypExpr(te, t.teFile, 8).(type) {
	case *ast.ArrayType, *ast.MapType, *ast.ChanType, *ast.FuncType, *ast.StructType:
		c.emit3(op, a, 0, 0, pos)
	case *ast.SelectorExpr:
		// a bound host type, whose kind the compiler does not know
		if sel, ok := te.(*ast.SelectorExpr); ok {
			c.emit3(op, a, 0, c.constIdx(sel.Sel.Name)+1, pos)
		}
	}
}

// keepElemTyp is keepTyp for a value that rhs reads out of a container or
// through a pointer. It reports whether rhs is such an expression.
func (c *compiler) keepElemTyp(op bytecode.Op, a int, rhs ast.Expr, res int, pos token.Pos) bool {
	from := bytecode.KeepElem
	var read, readOK bytecode.Op
	var at token.Pos
	switch x := rhs.(type) {
	case *ast.IndexExpr:
		read, readOK, at = bytecode.OpInstantiate, bytecode.OpIndexOK, x.Lbrack
	case *ast.UnaryExpr:
		if x.Op != token.ARROW {
			return false
		}
		read, readOK, at = bytecode.OpRecv, bytecode.OpRecvOK, x.Pos()
	case *ast.StarExpr:
		from = bytecode.KeepPointee
		read, readOK, at = bytecode.OpDeref, bytecode.OpDeref, x.Pos()
	default:
		return false
	}
	if res != 0 {
		return true
	}
	for i := len(c.ch.Code) - 1; i >= 0; i-- {
		ins := &c.ch.Code[i]
		if ins.Pos != at || ins.Op != read && ins.Op != readOK || ins.B != 0 {
			continue
		}
		ins.B = bytecode.KeepBase
		if ins.Op != bytecode.OpDeref && ins.Op != bytecode.OpInstantiate {
			ins.C = int32(len(c.ch.Sites))
			c.ch.Sites = append(c.ch.Sites, &bytecode.GlobalSite{})
		}
		c.emit3(op, a, from, int(ins.C), pos)
		return true
	}
	return true
}

// inferredBindTyp returns the declared type expression the i-th LHS
// name's RHS spells: the conversion/assert/literal type, or an empty
// interface when the RHS is interface-typed (any(v), an iface var, a
// .(I) assert). nil means the bind carries no static type.
func (c *compiler) inferredBindTyp(nlhs int, rhs []ast.Expr, i int) (ast.Expr, *syntax.File) {
	var r ast.Expr
	switch {
	case len(rhs) == nlhs:
		r = rhs[i]
	case len(rhs) == 1 && i == 0 && commaOkStatic(rhs[0]):
		// a multi-value RHS types only its first result — `x, ok :=
		// v.(T)` binds x to T.
		r = rhs[0]
	case len(rhs) == 1 && !commaOkStatic(rhs[0]):
		// a multi-result call: an interface-typed result declares the
		// interface, so that `x = nil` later is a nil interface.
		return c.ifaceBindTyp(c.withIface(c.nthResultOpTyp(rhs[0], i)), rhs[0].Pos())
	default:
		return nil, nil
	}
	if t := c.inferredTypExpr(r); t != nil {
		return t, nil
	}
	// an interface-typed RHS (any(v), an iface var, a call or a field)
	// declares an interface type with no literal: `var j = i` binds i's
	// I, not interface{}, so `&j` still builds *I.
	return c.ifaceBindTyp(c.ifaceOpTyp(r), r.Pos())
}

// ifaceBindTyp is the type expression a variable bound to an operand of
// type t is declared with when t is an interface; nil for any other type.
func (c *compiler) ifaceBindTyp(t opTyp, pos token.Pos) (ast.Expr, *syntax.File) {
	if !t.iface {
		return nil, nil
	}
	if t.ifaceTe == nil {
		return &ast.InterfaceType{Interface: pos, Methods: &ast.FieldList{}}, nil
	}
	return t.ifaceTe, t.ifaceFile
}

// ifaceIdentTypExpr resolves an interface-typed identifier's declared
// type expression for inferred stamping: a local's recorded declTyp, a
// package var's written type, or an inferred global's own spelled type
// (`var j = i` follows i's `var i = I(s)` to I). nil when unknown.
// fuel bounds the global-initializer recursion.
func (c *compiler) ifaceIdentTypExpr(id *ast.Ident, fuel int) (ast.Expr, *syntax.File) {
	if fuel <= 0 {
		return nil, nil
	}
	if b := c.fs.lookupBinding(id.Name); b != nil {
		return b.declTyp, b.declTypFile
	}
	if c.pkg != nil && c.pkg.Index != nil {
		if vd := runtime.ConcreteIndex(c.pkg.Index).Vars[id.Name]; vd != nil {
			if vs, ok := vd.Spec.(*ast.ValueSpec); ok {
				if vs.Type != nil {
					return vs.Type, vd.File
				}
				if len(vs.Values) == len(vs.Names) && vd.NameIdx < len(vs.Values) {
					rhs := vs.Values[vd.NameIdx]
					if t := c.inferredTypExpr(rhs); t != nil {
						return t, vd.File
					}
					if rid, ok := ast.Unparen(rhs).(*ast.Ident); ok {
						return c.ifaceIdentTypExpr(rid, fuel-1)
					}
					if t := c.identOpTyp(id); t.iface && t.ifaceTe != nil {
						if t.ifaceFile == nil {
							t.ifaceFile = vd.File
						}
						return t.ifaceTe, t.ifaceFile
					}
				}
			}
		}
	}
	return nil, nil
}

// inferredTypExpr returns the type expression an RHS spells when its
// static type is syntactically obvious — T(v) conversions, v.(T)
// asserts, T{...} composites and &T{...} — else nil.
func (c *compiler) inferredTypExpr(e ast.Expr) ast.Expr {
	switch x := ast.Unparen(e).(type) {
	case *ast.CallExpr:
		if c.conversionCall(x) {
			return x.Fun
		}
	case *ast.TypeAssertExpr:
		return x.Type // nil for the type-switch form — the caller skips
	case *ast.CompositeLit:
		return x.Type
	case *ast.UnaryExpr:
		if x.Op == token.AND {
			if lit, ok := ast.Unparen(x.X).(*ast.CompositeLit); ok && lit.Type != nil {
				return &ast.StarExpr{Star: x.OpPos, X: lit.Type}
			}
		}
	}
	return nil
}

// refTarget emits code pushing the assignment target's storage reference
// — the phase-1 operand evaluation Go runs before the right side: cells
// for names, FieldRef/IndexRef for `s.f` / `s[i]`, the pointer itself for
// `*p`. `_` pushes nil — OpSetRefs discards its value. pin is multi-assign
// mode: a deref/index operand evaluates to its value now (gc's ascompatee
// copies operands a previous target could overwrite — `p, *p = fp()` still
// writes the old pointee) instead of re-resolving the live storage at
// store time.
func (c *compiler) refTarget(lhs ast.Expr, pin, publish bool) {
	target := ast.Unparen(lhs)
	switch t := target.(type) {
	case *ast.Ident:
		if t.Name == "_" {
			c.emit(bytecode.OpNil, 0, 0, t.Pos())
			return
		}
		isUp, idx, ok := c.fs.find(t.Name)
		switch {
		case !ok:
			c.emit(bytecode.OpGlobalRef, c.nameIdx(t.Name), 0, t.Pos())
		case !isUp:
			// B: 1 when the ref can be published (a select base whose
			// member may bind it, an address-of), 0 for a transient
			// store target — only a transient ref may take a pooled
			// promotion cell.
			b := 0
			if publish {
				b = 1
			}
			c.emit(bytecode.OpLocalRef, idx, b, t.Pos())
		default:
			c.emit(bytecode.OpUpvalRef, idx, 0, t.Pos())
		}
	case *ast.SelectorExpr:
		// B=1: store target — the nil-base check defers to the store so
		// the RHS still evaluates first (p.f = before()). The base is a
		// storage ref, not a value snapshot: `s.f` is s's storage + f,
		// so `s.f = replace(&s)` still targets s's live fields after the
		// RHS rewrites the whole variable. gc drills a value-field path
		// to its named root the same way — only `(*p).f`'s pointer
		// operand pins (handled by refTargetBase).
		c.refTargetBase(t.X, pin, publish)
		// B=1 store target; +2 pins pointer bases (multi-assign): p.f
		// is an implicit indirection whose operand gc saves before the
		// stores, so `p, p.f = new(T), v` writes the old pointee.
		b := 1
		if pin {
			b |= 2
		}
		c.emit(bytecode.OpFieldRef, c.nameIdx(t.Sel.Name), b, t.Pos())
	case *ast.IndexExpr:
		// B=1: the ref is a store target — a map element is legal here
		// (m[k] = v), unlike `&` which Go forbids on map values, and the
		// bounds check defers to the store so the RHS evaluates first.
		// Single-assign keeps the storage ref (s[i] resolves s at store
		// time — `s[i] = f()` writes the new slice when f replaces s);
		// multi-assign pins the container value like gc's save pass
		// (`s, s[i] = f()` writes the old s's element).
		if pin {
			c.aliasBase(t.X)
		} else {
			c.refTargetBase(t.X, pin, publish)
		}
		c.expr(t.Index)
		c.emit(bytecode.OpIndexRef, 0, 1, t.Lbrack)
	case *ast.StarExpr:
		if pin {
			// `*p` pins the pointer operand — `p, *p = fp()` writes
			// through the old p like gc's operand save, not the nil p
			// lands after the earlier store.
			c.expr(t.X)
		} else if c.isStorageBase(t.X) {
			// `*p` is the location p points at — resolve p's storage at
			// store time so `*p = f()` still writes the live pointee
			// when f reseats p.
			c.refTargetBase(t.X, pin, publish)
			c.emit(bytecode.OpDerefRef, 0, 0, t.Pos())
		} else {
			c.expr(t.X)
		}
	default:
		c.trapCode(lhs.Pos(), runtime.TrapCodeUnsupported, "unsupported assignment target %T", lhs)
	}
}

// storageShape reports whether e — parens transparent — has a
// storage-location shape: an identifier, field selection, element
// index, or nested dereference. indexList counts an F[T, ...]
// instantiation index in: `range *e` accepts the shape, store targets
// do not.
func storageShape(e ast.Expr, indexList bool) bool {
	switch ast.Unparen(e).(type) {
	case *ast.Ident, *ast.SelectorExpr, *ast.IndexExpr, *ast.StarExpr:
		return true
	case *ast.IndexListExpr:
		return indexList
	}
	return false
}

// isStorageBase reports whether an expression denotes a storage
// location (an ident, field, element, or deref of one) — as opposed to
// a value-producing expression like a call, whose pointer result is the
// target itself.
func (c *compiler) isStorageBase(e ast.Expr) bool {
	return storageShape(e, false)
}

// selectorBaseIsVar reports whether a selector's base denotes a mutable
// lvalue whose storage ref a pointer receiver can write through. Type
// names and other value-shaped bases stay values: method expressions
// (T.M, F[T].M, (*T).M) resolve on the type, a call result has no
// storage, and a package qualifier is guarded inside refTargetBase.
func (c *compiler) selectorBaseIsVar(e ast.Expr) bool {
	e = ast.Unparen(e)
	switch t := e.(type) {
	case *ast.Ident:
		// a var (local, upval, or package-level) has storage; a type
		// name selects a method expression on the type, and an
		// unresolved name is an import or an error that OpGlobal
		// reports better than OpGlobalRef ("undefined: fmt").
		info, found := c.resolveName(t.Name)
		return found && !info.isType
	case *ast.SelectorExpr:
		// x.f.M binds &x.f. The path to f may start at an element, or
		// at the pointer that a call, an assertion or a receive gives.
		switch x := ast.Unparen(t.X).(type) {
		case *ast.IndexExpr:
			return !c.isTypeForm(x.Index) && c.refableIndexBase(x.X)
		case *ast.CallExpr, *ast.TypeAssertExpr, *ast.UnaryExpr:
			return true
		}
		return c.isImportOperand(t.X) || c.selectorBaseIsVar(t.X)
	case *ast.IndexExpr:
		// refable elements went through the index-ref branch already;
		// F[T] instantiations and non-refable bases stay values.
		return false
	case *ast.StarExpr:
		// (*p).M binds the pointee's ref; (*T).M, (*F[T]).M and
		// (*pkg.T).M are pointer method expressions on the type.
		return c.starOperandIsValue(t.X)
	}
	return false
}

// indexOperand unwraps parens and reports e as an index expression.
func indexOperand(e ast.Expr) (*ast.IndexExpr, bool) {
	ix, ok := ast.Unparen(e).(*ast.IndexExpr)
	return ix, ok
}

// refableIndexBase reports whether an index operand's base denotes
// storage a selector's element ref can resolve — a var, a nested
// lvalue (x.f[i], (*p)[i], a[i][j]) — so a pointer-receiver method
// writes through like (&s[i]).M(). A type name means F[T]
// instantiation and stays on the value path.
func (c *compiler) refableIndexBase(e ast.Expr) bool {
	e = ast.Unparen(e)
	switch t := e.(type) {
	case *ast.Ident:
		info, found := c.resolveName(t.Name)
		return found && !info.isType
	case *ast.SelectorExpr:
		return true
	case *ast.IndexExpr, *ast.StarExpr, *ast.CallExpr:
		return true
	}
	return false
}

// aliasBase emits the container operand of an index store or
// address-of by value — `h[k]` in `h[k][i] = v` / `&h[k][i]`, pinned by a
// multi-assign. Each nested element read it emits (OpIndex B=1) keeps a
// boxed host map or slice element over its host storage, where the plain
// read (OpInstantiate) hands a write a script copy, and an array or struct
// element of a script container stays that container's storage; every other
// base reads as c.expr does.
func (c *compiler) aliasBase(e ast.Expr) {
	if ix, ok := indexOperand(e); ok && !c.isTypeForm(ix.Index) {
		c.aliasBase(ix.X)
		c.expr(ix.Index)
		c.emit(bytecode.OpIndex, 0, 1, ix.Lbrack)
		return
	}
	if sel, ok := ast.Unparen(e).(*ast.SelectorExpr); ok && c.selectsElement(sel.X) {
		c.aliasBase(sel.X)
		c.emit(bytecode.OpSelect, c.nameIdx(sel.Sel.Name), 0, sel.Sel.Pos())
		return
	}
	c.expr(e)
}

// selectsElement reports whether e is an element read, or fields of one
// (`a[i]`, `a[i].b`): c.expr would copy the element's struct.
func (c *compiler) selectsElement(e ast.Expr) bool {
	for {
		e = ast.Unparen(e)
		if ix, ok := indexOperand(e); ok {
			return !c.isTypeForm(ix.Index)
		}
		sel, ok := e.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		e = sel.X
	}
}

// refTargetBase emits the operand of a field/index ref — a storage ref
// for addressable bases (idents, fields, elements, derefs), the
// evaluated value for anything else (e.g. a call returning a pointer).
// pin propagates multi-assign pinning into deref bases (`(*p).f`).
func (c *compiler) refTargetBase(e ast.Expr, pin, publish bool) {
	// A package name evaluates to the package object — it has no
	// storage ref, and OpFieldRef/OpSelect must see the value.
	if id, isIdent := e.(*ast.Ident); isIdent {
		if c.isImportName(id.Name) {
			c.selectorValueBase(e)
			return
		}
		if info, found := c.resolveName(id.Name); !found || info.isType {
			// Unresolved at compile: under deferred facts the name may
			// be an import the index never consulted — emit the value
			// read so a package object still reaches OpFieldRef (a
			// real global resolves as a name, and a missing one traps
			// on the read the same way GlobalRef would).
			c.selectorValueBase(e)
			return
		}
	}
	if c.isStorageBase(e) {
		c.refTarget(e, pin, publish)
		return
	}
	c.expr(e)
}

// isImportName reports whether an identifier names an import in this
// file's scope (unless a closer declaration shadows it) — `pkg.X = v`
// assigns through the package value, not a storage ref.
func (c *compiler) isImportName(name string) bool {
	if _, _, found := c.fs.find(name); found {
		return false
	}
	_, ok := c.importRef(name)
	return ok
}

// importRef resolves an identifier to this file's import ref: first by
// the recorded local name, then by the package clause when it differs
// from the path's last element — Scopes keys on the basename, so
// `foo.V` misses when the clause says `package realname`. The clause
// probe reads package metadata only; it must not materialize the import.
func (c *compiler) importRef(name string) (*runtime.ImportRef, bool) {
	// a local declaration shadows the import name: `unsafe := f()` in
	// a function means `unsafe.Sizeof(x)` calls a field or method, not
	// the intrinsic — its argument must be evaluated like any call.
	// Under pkgScopeTyp the spelling comes from a package decl, whose
	// scope has no function-local bindings — the check stands down
	// and the decl file's imports answer instead.
	if c.pkgScopeTyp == nil && c.fs != nil && c.fs.lookupBinding(name) != nil {
		return nil, false
	}
	if ref, ok := c.synthImports[name]; ok {
		return ref, true
	}
	// a deferred-eval fragment recompiled in a fresh pass meets the
	// `.imp:` qualifier without this instance's mint table — the
	// runtime registry still binds it.
	if strings.HasPrefix(name, ".imp:") {
		if ref := runtime.SynthImportRef(name); ref != nil {
			return ref, true
		}
	}
	if c.pkg == nil {
		return nil, false
	}
	file := c.file
	if c.pkgScopeTyp != nil {
		file = c.pkgScopeTyp
	}
	if file == nil {
		return nil, false
	}
	return c.pkgImportRef(c.pkg, file, name)
}

// storeTarget emits the store for one LHS expression; the value is on stack.
func (c *compiler) storeTarget(lhs ast.Expr, isDefine bool) {
	switch t := lhs.(type) {
	case *ast.Ident:
		if t.Name == "_" {
			c.emit(bytecode.OpPop, 0, 0, t.Pos())
			return
		}
		if isDefine && !c.fs.inCurrentBlock(t.Name) {
			slot := c.fs.declare(t.Name, t.Pos())
			c.emit(bytecode.OpNewLocal, slot, 0, t.Pos())
		} else {
			c.setRef(t.Name, t.Pos())
		}
	case *ast.SelectorExpr:
		// stack: [.. v]; eval base -> [v base]; swap -> [base v];
		// OpSetField pops v then base.
		c.selectorValueBase(t.X)
		c.emit(bytecode.OpSwap, 0, 0, t.Pos())
		c.emit(bytecode.OpSetField, c.nameIdx(t.Sel.Name), 0, t.Pos())
	case *ast.IndexExpr:
		// stack: [v]; eval base,idx -> [v base idx]; rot3 -> [base idx v]
		c.aliasBase(t.X)
		c.expr(t.Index)
		c.emit(bytecode.OpRot3, 0, 0, t.Pos())
		c.emit(bytecode.OpSetIndex, 0, 0, t.Lbrack)
	case *ast.StarExpr:
		c.expr(t.X)
		c.emit(bytecode.OpSwap, 0, 0, t.Pos())
		c.emit(bytecode.OpSetInd, 0, 0, t.Pos())
	default:
		c.trapCode(lhs.Pos(), runtime.TrapCodeUnsupported, "unsupported assignment target %T", lhs)
	}
}
