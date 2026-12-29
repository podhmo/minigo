package typedef

import (
	"context"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"reflect"
	"strconv"
	"strings"

	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
)

// importPackageAt resolves the package an unqualified qualifier names:
// a file-scope import (alias, or the package clause's real name for an
// unaliased import whose clause differs from the path basename), the
// context's own package when spelled by path, or — as exprOf emits —
// an import path loaded directly.
func (r *Resolver) ImportPackageAt(from *runtime.TypeDef, name string) (*runtime.Package, error) {
	if from == nil || from.Pkg == nil {
		return nil, fmt.Errorf("cannot resolve package %s", name)
	}
	var scope map[string]*runtime.ImportRef
	if from.File != nil {
		scope = from.Pkg.Scopes[from.File]
	}
	ref, ok := scope[name]
	if !ok && from.File != nil {
		for _, r := range from.Pkg.Imports[from.File] {
			if r.Alias != "" {
				continue
			}
			// LocateName reads only the package clause; materializing every
			// candidate here would parse and index packages the program never
			// qualified through.
			if runtime.ImportPackageName(r) == name {
				ref, ok = r, true
				break
			}
		}
	}
	if !ok {
		if from.Pkg.Path == name {
			return from.Pkg, nil
		}
		path := name
		// a `.imp:` qualifier was minted by the compiler's
		// synthImportName for a package the calling file cannot
		// spell — the path is embedded in the name itself.
		if strings.HasPrefix(name, ".imp:") {
			path = strings.TrimPrefix(name, ".imp:")
			// minted names carry a uniqueness suffix past the path
			// (`.imp:path#seq`) — strip it for the load.
			if i := strings.IndexByte(path, '#'); i >= 0 {
				path = path[:i]
			}
		}
		ref = &runtime.ImportRef{Path: path, Load: func(path string) (*runtime.Package, error) {
			return r.loadPath(context.Background(), path)
		}}
	}
	return runtime.MaterializeImport(ref)
}

// constExprOf implements the Hooks.DeferredConst hook (M4-7c): whether
// the site's expression is a constant expression under ctx — compile's
// isConstExprDepth answered under AllowIndex: qualified package members
// answer from the package's index and globals at runtime.
func (r *Resolver) ConstExprOf(site *bytecode.CallSite, ctx *runtime.TypeDef) (bool, error) {
	return r.constExpr(ctx, site.Consts, site.Expr)
}

// constExpr is the runtime counterpart of compile's isConstExprDepth —
// gc's rule, not the compile-time conservative one: where compile had
// to be sure, the runtime can look a member up for real.
func (r *Resolver) constExpr(ctx *runtime.TypeDef, consts map[string]bool, x ast.Expr) (bool, error) {
	switch t := x.(type) {
	case *ast.ParenExpr:
		return r.constExpr(ctx, consts, t.X)
	case *ast.BasicLit:
		return true, nil
	case *ast.Ident:
		switch t.Name {
		case "true", "false", "iota":
			return true, nil
		}
		if v, ok := consts[t.Name]; ok {
			// a local declaration answers for the name — const or not.
			return v, nil
		}
		if ctx == nil || ctx.Pkg == nil {
			return false, nil
		}
		if ctx.Pkg.Index != nil {
			if _, ok := runtime.ConcreteIndex(ctx.Pkg.Index).Consts[t.Name]; ok {
				return true, nil
			}
		}
		if v, ok := ctx.Pkg.Globals.Get(t.Name); ok {
			_, isU := v.(*runtime.UConst)
			return isU, nil
		}
		return false, nil
	case *ast.SelectorExpr:
		id, ok := t.X.(*ast.Ident)
		if !ok {
			return false, nil
		}
		p, err := r.ImportPackageAt(ctx, id.Name)
		if err != nil {
			return false, err
		}
		if p == nil {
			return false, nil
		}
		if p.Index != nil {
			if _, ok := runtime.ConcreteIndex(p.Index).Consts[t.Sel.Name]; ok {
				return true, nil
			}
		}
		if v, ok := p.Globals.Get(t.Sel.Name); ok {
			_, isU := v.(*runtime.UConst)
			return isU, nil
		}
		return false, nil
	case *ast.UnaryExpr:
		switch t.Op {
		case token.ADD, token.SUB, token.XOR, token.NOT:
			return r.constExpr(ctx, consts, t.X)
		}
		return false, nil
	case *ast.BinaryExpr:
		a, err := r.constExpr(ctx, consts, t.X)
		if !a || err != nil {
			return a, err
		}
		return r.constExpr(ctx, consts, t.Y)
	case *ast.CallExpr:
		if t.Ellipsis.IsValid() || len(t.Args) == 0 {
			return false, nil
		}
		switch f := ast.Unparen(t.Fun).(type) {
		case *ast.Ident:
			// a same-package decl shadows the builtin name.
			if ctx != nil && ctx.Pkg != nil && ctx.Pkg.Index != nil {
				if _, shadow := runtime.ConcreteIndex(ctx.Pkg.Index).Lookup(f.Name); shadow {
					return false, nil
				}
			}
			switch f.Name {
			case "len", "cap":
				if len(t.Args) != 1 {
					return false, nil
				}
				arg := t.Args[0]
				if f.Name == "len" {
					if c, err := r.constExpr(ctx, consts, arg); c || err != nil {
						return c, err // len of a constant string
					}
				}
				// len/cap of an array-typed operand is constant even
				// though the operand is not — `len(p.A)` asks the
				// declared type, so the runtime answer resolves it
				// instead of probing the operand's constness.
				if r.lenOperandCalls(ctx, arg) {
					return false, nil
				}
				td, _, err := r.valueTyp(ctx, arg)
				if err != nil || td == nil {
					return false, nil
				}
				u, err := r.Underlying(td)
				if err != nil || u == nil {
					return false, nil
				}
				if u.Kind == runtime.KindPointer && u.Elem != nil {
					if u2, err2 := r.Underlying(u.Elem); err2 == nil && u2 != nil {
						u = u2
					}
				}
				return runtime.ArrayTypedef(u), nil
			case "min", "max", "real", "imag", "complex":
				for _, a := range t.Args {
					c, err := r.constExpr(ctx, consts, a)
					if !c || err != nil {
						return c, err
					}
				}
				return true, nil
			}
			// a conversion keeps the constant when the target's
			// underlying is a basic type (`[]byte("s")` does not).
			td, err := r.ResolveTypeRef(ctx, f)
			if err != nil || td == nil {
				return false, nil
			}
			u, err := r.Underlying(td)
			if err != nil || u == nil || u.Kind != runtime.KindNamedBasic {
				return false, nil
			}
			if len(t.Args) != 1 {
				return false, nil
			}
			return r.constExpr(ctx, consts, t.Args[0])
		case *ast.SelectorExpr:
			switch f.Sel.Name {
			case "Sizeof", "Alignof", "Offsetof":
			default:
				return false, nil
			}
			id, ok := f.X.(*ast.Ident)
			if !ok || len(t.Args) != 1 {
				return false, nil
			}
			p, err := r.ImportPackageAt(ctx, id.Name)
			if err != nil {
				return false, err
			}
			return p != nil && p.Path == "unsafe", nil
		}
	}
	return false, nil
}

// lenOperandCalls mirrors the compile-side len/cap rule: an operand
// containing a call or receive is never a constant operand, while a
// conversion is transparent and descends into its args.
func (r *Resolver) lenOperandCalls(ctx *runtime.TypeDef, ex ast.Expr) bool {
	calls := false
	ast.Inspect(ex, func(n ast.Node) bool {
		if calls || n == nil {
			return false
		}
		switch t := n.(type) {
		case *ast.FuncLit:
			return false // body calls run at invocation, not operand time
		case *ast.CallExpr:
			if td, err := r.ResolveTypeRef(ctx, t.Fun); err == nil && td != nil {
				return true
			}
			calls = true
			return false
		case *ast.UnaryExpr:
			if t.Op == token.ARROW {
				calls = true
				return false
			}
		}
		return true
	})
	return calls
}

// callResultTypOf answers a call's want-th result typedef from the
// callee's declared signature: `p.F(v)` under IndexedOnly resolves
// p.F's FuncType and returns the declared result's typedef, without
// ever calling F. want is 0 for a value operand, n for the synthetic
// `f(args)[n]` marker a deferred multi-result bind leaves behind. A
// member that is not a source function, an out-of-range want, or a
// result spelling a type parameter reports unknown — the intrinsic or
// gate stays silent like before.
func (r *Resolver) callResultTypOf(ctx *runtime.TypeDef, fun ast.Expr, want, depth int) (*runtime.TypeDef, bool, error) {
	if depth > 8 {
		return nil, false, nil
	}
	var m runtime.Value
	switch t := ast.Unparen(fun).(type) {
	case *ast.SelectorExpr:
		id, ok := t.X.(*ast.Ident)
		if !ok {
			return nil, false, nil
		}
		p, err := r.ImportPackageAt(ctx, id.Name)
		if err != nil {
			return nil, false, err
		}
		if p == nil {
			return nil, false, nil
		}
		m, err = runtime.Member(p, t.Sel.Name, r.materialize)
		if err != nil {
			return nil, false, nil
		}
	case *ast.Ident:
		if ctx == nil || ctx.Pkg == nil {
			return nil, false, nil
		}
		var err error
		m, err = runtime.Member(ctx.Pkg, t.Name, r.materialize)
		if err != nil {
			return nil, false, nil
		}
	default:
		return nil, false, nil
	}
	f, ok := m.(*runtime.Function)
	if !ok {
		if bf, isBuiltin := m.(*runtime.BuiltinFunc); isBuiltin {
			return r.hostFuncResultTyp(bf, want), false, nil
		}
		return nil, false, nil
	}
	if f.Decl == nil || f.Decl.Type == nil || f.Decl.Type.Results == nil {
		return nil, false, nil
	}
	// walk the result fields by arity — `func() (a, b int, s string)`
	// wants List[0] for want∈{0,1} and List[1] for want==2.
	res := f.Decl.Type.Results
	rt := ast.Expr(nil)
	pos := 0
	for _, rf := range res.List {
		arity := len(rf.Names)
		if arity == 0 {
			arity = 1
		}
		if want < pos+arity {
			rt = rf.Type
			break
		}
		pos += arity
	}
	if rt == nil {
		return nil, false, nil
	}
	if resultSpellsParam(f.Decl, rt) {
		// `F[T any](v T) T` or `G[T]() [1]T` — the result binds at the
		// call site, and resolving T against the package's decls would
		// answer a same-named package type instead.
		return nil, false, nil
	}
	// keep the declared `*` levels — `*ClientTrace` is a nilable
	// pointer, and resolving to its pointee would answer a named
	// struct for the nil check.
	td, err := r.StarKeepingTypedef(&runtime.TypeDef{Pkg: f.Pkg, File: f.File}, rt)
	if err != nil {
		return nil, false, nil
	}
	return td, false, nil
}

// hostFuncResultTyp answers a bound host function's want-th result
// typedef from its reflect signature. This is a metadata read, not a
// call: unsafe.Sizeof's operand must never evaluate just because the
// callee is host-bound. Named results resolve through already-loaded
// packages; predeclared scalars use the shared basic typedefs.
func (r *Resolver) hostFuncResultTyp(fn *runtime.BuiltinFunc, want int) *runtime.TypeDef {
	if fn == nil || fn.Target == nil {
		return nil
	}
	ft := reflect.TypeOf(fn.Target)
	if ft.Kind() != reflect.Func || want < 0 || want >= ft.NumOut() {
		return nil
	}
	rt := ft.Out(want)
	if rt.PkgPath() == "" {
		return runtime.BasicTypedef(rt.Name())
	}
	return r.hostTwin(rt)
}

// foldArrayLens walks a type expression and publishes the constant
// length of every array it contains — resolveTypeRef mints array
// typedefs without running their length expression, and readers like
// minireflect.Len only accept a literal or a [FoldArrayLen] fold.
func (r *Resolver) foldArrayLens(from *runtime.TypeDef, x ast.Expr) {
	ast.Inspect(x, func(n ast.Node) bool {
		at, ok := n.(*ast.ArrayType)
		if !ok || at.Len == nil {
			return true
		}
		if _, done := runtime.FoldedArrayLen(from.Pkg, at); done {
			return true
		}
		if n, ok := r.constIntValue(from, at.Len); ok {
			runtime.FoldArrayLen(from.Pkg, at, n)
		}
		return true
	})
}

// constIntValue evaluates an integer-constant expression in a package
// context — literals, unary/binary arithmetic, and named constants
// (local or qualified). It never runs code: unsafe.Sizeof's argument
// must not evaluate, and neither does a `[N]T` in a signature.
func (r *Resolver) constIntValue(from *runtime.TypeDef, x ast.Expr) (int64, bool) {
	switch t := ast.Unparen(x).(type) {
	case *ast.BasicLit:
		cv := constant.MakeFromLiteral(t.Value, t.Kind, 0)
		if iv, ok := constant.Int64Val(constant.ToInt(cv)); ok {
			return iv, true
		}
	case *ast.UnaryExpr:
		v, ok := r.constIntValue(from, t.X)
		if !ok {
			return 0, false
		}
		cv := constant.UnaryOp(t.Op, constant.MakeInt64(v), 0)
		if iv, ok := constant.Int64Val(constant.ToInt(cv)); ok {
			return iv, true
		}
	case *ast.BinaryExpr:
		a, ok := r.constIntValue(from, t.X)
		if !ok {
			return 0, false
		}
		b, ok := r.constIntValue(from, t.Y)
		if !ok {
			return 0, false
		}
		// constant.BinaryOp rejects shifts — they go through Shift.
		// Go defines x >> 64 as 0 (x >= 0), and a SHL that large can't
		// spell an array length, so only counts under 64 reach Shift.
		if t.Op == token.SHL || t.Op == token.SHR {
			if b < 0 {
				return 0, false
			}
			if b >= 64 {
				return 0, t.Op == token.SHR && a >= 0
			}
			cv := constant.Shift(constant.MakeInt64(a), t.Op, uint(b))
			if iv, ok := constant.Int64Val(constant.ToInt(cv)); ok {
				return iv, true
			}
			return 0, false
		}
		op := t.Op
		if op == token.QUO {
			op = token.QUO_ASSIGN // integer division
		}
		cv := constant.BinaryOp(constant.MakeInt64(a), op, constant.MakeInt64(b))
		if iv, ok := constant.Int64Val(constant.ToInt(cv)); ok {
			return iv, true
		}
	case *ast.Ident:
		v, ok := r.constValueOf(from, t.Name)
		return v, ok
	case *ast.SelectorExpr:
		id, ok := t.X.(*ast.Ident)
		if !ok {
			return 0, false
		}
		p, err := r.ImportPackageAt(from, id.Name)
		if err != nil || p == nil {
			return 0, false
		}
		return r.constValueOf(&runtime.TypeDef{Pkg: p, File: from.File}, t.Sel.Name)
	}
	return 0, false
}

// constValueOf answers a named constant's int64 value: the package's
// bound globals first (UConst), then the index's const decls
// materialized lazily — `const N = 4` declared below the use site.
func (r *Resolver) constValueOf(from *runtime.TypeDef, name string) (int64, bool) {
	if from == nil || from.Pkg == nil {
		return 0, false
	}
	if gv, ok := from.Pkg.Globals.Get(name); ok {
		if c, ok := gv.(*runtime.Cell); ok && c.ReadOnly {
			gv = c.Value() // the constant's declaration has run
		}
		if iv, ok := constIntOf(gv); ok {
			return iv, true
		}
	}
	if from.Pkg.Index != nil {
		if d := runtime.ConcreteIndex(from.Pkg.Index).Consts[name]; d != nil {
			if mv, err := r.materialize(from.Pkg, d); err == nil {
				return constIntOf(mv)
			}
		}
	}
	return 0, false
}

// constIntOf is the value of an integer constant, typed or not.
func constIntOf(v runtime.Value) (int64, bool) {
	switch x := runtime.Unwrap(v).(type) {
	case *runtime.UConst:
		return runtime.ConstInt64(x)
	case int64:
		return x, true
	}
	return 0, false
}

// funcDeclHasParam reports whether name is one of d's declared type
// parameters — compile/typehint.go's funcTypeHasParam counterpart for
// the run-time resolver.
func funcDeclHasParam(d *ast.FuncDecl, name string) bool {
	tps := d.Type.TypeParams
	if tps == nil {
		return false
	}
	for _, tp := range tps.List {
		for _, n := range tp.Names {
			if n.Name == name {
				return true
			}
		}
	}
	return false
}

// resultSpellsParam reports whether a result type expression spells
// any of the func's declared type parameters, at any depth — `T`,
// `[8]T`, `map[string]T`, `Pair[T, U]` all count.
func resultSpellsParam(d *ast.FuncDecl, rt ast.Expr) bool {
	found := false
	ast.Inspect(rt, func(n ast.Node) bool {
		if found {
			return false
		}
		if f, ok := n.(*ast.Field); ok {
			// a field's NAME is not a type reference — only its type
			// expression can spell a type parameter. `struct{ T int }`
			// returning from F[T] is a concrete answer, not T.
			ast.Inspect(f.Type, func(m ast.Node) bool {
				if id, ok := m.(*ast.Ident); ok && funcDeclHasParam(d, id.Name) {
					found = true
				}
				return !found
			})
			return false
		}
		if id, ok := n.(*ast.Ident); ok && funcDeclHasParam(d, id.Name) {
			found = true
		}
		return !found
	})
	return found
}

// valueTypOf implements the Hooks.DeferredValueTyp hook (M4-7c): the
// typedef a value expression carries — a qualified package member's
// declared or inferred type, or an untyped constant's default type.
// nil is a lawful answer: the gate stays silent on what it can't type.
func (r *Resolver) ValueTypOf(site *bytecode.CallSite, ctx *runtime.TypeDef) (*runtime.TypeDef, bool, error) {
	return r.valueTyp(ctx, site.Expr)
}

func (r *Resolver) valueTyp(ctx *runtime.TypeDef, x ast.Expr) (*runtime.TypeDef, bool, error) {
	return r.valueTypDepth(ctx, x, 0)
}

func (r *Resolver) valueTypDepth(ctx *runtime.TypeDef, x ast.Expr, depth int) (*runtime.TypeDef, bool, error) {
	switch t := x.(type) {
	case *ast.ParenExpr:
		return r.valueTypDepth(ctx, t.X, depth)
	case *ast.BasicLit:
		return basicLitTypedef(t.Kind), true, nil
	case *ast.Ident:
		if t.Name == "nil" {
			// nil is never a package member — looking it up would
			// re-enter the package's init-once during a deferred
			// gate that runs inside that very initializer.
			return nil, false, nil
		}
		if ctx == nil || ctx.Pkg == nil {
			return nil, false, nil
		}
		return r.MemberTypOf(ctx.Pkg, t.Name, depth+1)
	case *ast.UnaryExpr:
		if t.Op != token.SUB && t.Op != token.ADD {
			return nil, false, nil
		}
		return r.valueTypDepth(ctx, t.X, depth+1)
	case *ast.CallExpr:
		// a conversion T(v) carries T's typedef; anything else is a
		// call whose result typedef comes from the callee's declared
		// signature — never by running the call (`unsafe.Sizeof`
		// evaluates nothing, and neither does the gate).
		td, err := r.StarKeepingTypedef(ctx, t.Fun)
		if err == nil && td != nil {
			return td, false, nil
		}
		return r.callResultTypOf(ctx, t.Fun, 0, depth+1)
	case *ast.IndexExpr:
		// a synthetic bind-site marker the compiler emits for a
		// deferred multi-result call — `f(args)[i]` asks the callee's
		// i-th declared result typedef. The explicit index tells it
		// apart from the element marker `f(args)`-less `src`, which
		// asks the operand's element typedef — including a call's
		// 0-th result's element (`for _, v := range p.Ints()`).
		if call, ok := ast.Unparen(t.X).(*ast.CallExpr); ok && t.Index != nil {
			// the marker's synthetic literal carries no source position;
			// a REAL `f()[0]` — say `var Rows = makeRows()[0]` — indexes
			// into the result and falls through to the element walk.
			if lit, ok2 := t.Index.(*ast.BasicLit); ok2 && lit.ValuePos == token.NoPos {
				i, _ := strconv.Atoi(lit.Value)
				return r.callResultTypOf(ctx, call.Fun, i, depth+1)
			}
		}
		td, _, err := r.valueTypDepth(ctx, t.X, depth+1)
		if err != nil || td == nil {
			return nil, false, err
		}
		// `for _, v := range s` binds rune for a string operand —
		// elemOf answers the string itself, not what ranging yields.
		if u, uerr := r.Underlying(td); uerr == nil && u != nil &&
			u.Kind == runtime.KindNamedBasic &&
			runtime.CanonicalBasicName(u.Name) == "string" {
			return runtime.BasicTypedef("rune"), false, nil
		}
		etd, err := r.ElemOf(td)
		if err != nil || etd == nil {
			return nil, false, err
		}
		return etd, false, nil
	case *ast.IndexListExpr:
		// a synthetic bind-site marker for a deferred range's key var:
		// int for array/slice/string, the map's key type, the channel's
		// element, and the operand's own typedef for an integer range.
		td, _, err := r.valueTypDepth(ctx, t.X, depth+1)
		if err != nil || td == nil {
			return nil, false, err
		}
		u, err := r.Underlying(td)
		if err != nil || u == nil {
			return nil, false, err
		}
		switch u.Kind {
		case runtime.KindSlice, runtime.KindArray, runtime.KindPointer:
			// `*arr` ranges over the array — either way the key var is int.
			return runtime.BasicTypedef("int"), false, nil
		case runtime.KindNamedBasic:
			switch runtime.CanonicalBasicName(u.Name) {
			case "string":
				return runtime.BasicTypedef("int"), false, nil
			case "int", "int8", "int16", "int32", "int64",
				"uint", "uint8", "uint16", "uint32", "uint64", "uintptr":
				// `for i := range n` — i takes n's own type.
				return td, false, nil
			}
			return nil, false, nil
		case runtime.KindMap:
			if mt, ok := u.Anon.(*ast.MapType); ok {
				kt, err := r.ResolveTypeRef(u, mt.Key)
				if err == nil && kt != nil {
					return kt, false, nil
				}
			}
			return nil, false, nil
		case runtime.KindChan:
			etd, err := r.ElemOf(u)
			if err != nil || etd == nil {
				return nil, false, err
			}
			return etd, false, nil
		}
		return td, false, nil
	case *ast.SelectorExpr:
		id, ok := t.X.(*ast.Ident)
		if !ok {
			return nil, false, nil
		}
		p, err := r.ImportPackageAt(ctx, id.Name)
		if err != nil {
			return nil, false, err
		}
		if p == nil {
			return nil, false, nil
		}
		return r.MemberTypOf(p, t.Sel.Name, depth+1)
	}
	return nil, false, nil
}

// basicLitTypedef is the default typedef of an untyped literal — the
// runtime answer to a const decl's `const C = 'a'`.
func basicLitTypedef(k token.Token) *runtime.TypeDef {
	switch k {
	case token.CHAR:
		return runtime.BasicTypedef("rune")
	case token.STRING:
		return runtime.BasicTypedef("string")
	case token.INT:
		return runtime.BasicTypedef("int")
	case token.FLOAT:
		return runtime.BasicTypedef("float64")
	case token.IMAG:
		return runtime.BasicTypedef("complex128")
	}
	return nil
}

// memberTypOf resolves the typedef carried by package member name: the
// value's own tag when present, a host-scalar match against the
// package's typedefs (`time.Second` binds a bare int64 but time
// declares Duration), or — for source packages — the declaration's
// written or inferred type read in the declaring file's scope.
func (r *Resolver) MemberTypOf(p *runtime.Package, name string, depth int) (*runtime.TypeDef, bool, error) {
	if depth > 8 {
		return nil, false, nil
	}
	m, err := runtime.Member(p, name, r.materialize)
	if err != nil {
		return nil, false, nil
	}
	if td, untyped := memberTyp(m); td != nil {
		return td, untyped, nil
	}
	if p.Globals != nil {
		if td := hostScalarTypedef(p, m); td != nil {
			return td, false, nil
		}
	}
	if p.Index == nil {
		return nil, false, nil
	}
	d := runtime.ConcreteIndex(p.Index).Consts[name]
	if d == nil {
		d = runtime.ConcreteIndex(p.Index).Vars[name]
	}
	if d == nil {
		return nil, false, nil
	}
	vs, ok := d.Spec.(*ast.ValueSpec)
	if !ok {
		return nil, false, nil
	}
	mctx := &runtime.TypeDef{Pkg: p, File: d.File}
	effType := vs.Type
	var val ast.Expr
	if len(vs.Values) == 0 {
		effType = d.InheritedType
		if d.NameIdx < len(d.Inherited) {
			val = d.Inherited[d.NameIdx]
		}
	} else if d.NameIdx < len(vs.Values) {
		val = vs.Values[d.NameIdx]
	}
	if effType == nil && d.Kind == index.VarDecl {
		effType = runtime.ConcreteIndex(p.Index).BuiltinMakeType(val)
	}
	if effType != nil {
		td, err := r.ResolveTypeRef(mctx, effType)
		return td, false, err
	}
	return r.valueTypDepth(mctx, val, depth+1)
}

// hostScalarTypedef finds the package typedef whose HostScalar Go type
// matches m's — bound packages store typedefs as globals and consts as
// raw host values (compile's hostScalarTypeDefOf counterpart).
func hostScalarTypedef(p *runtime.Package, m runtime.Value) *runtime.TypeDef {
	return runtime.HostScalarTypedefOf(p, m)
}

// memberTyp is the typedef a package member carries for the compare
// gate: a Named value's tag, a cell's declared slot, an untyped
// constant's default type. Non-value members and unshaped values give
// nil — the gate stays silent.
// memberTyp is the typedef a package member carries for the compare
// gate — plus whether the member is an untyped constant, which a
// maybe-untyped operand adopts instead of gating on its default type.
func memberTyp(m runtime.Value) (*runtime.TypeDef, bool) {
	for {
		switch v := m.(type) {
		case *runtime.Named:
			return v.Typ, false
		case *runtime.Cell:
			if typ := v.DeclaredTyp(); typ != nil {
				return typ, false
			}
			m = v.Value()
		case *runtime.UConst:
			return uconstTypedef(v), true
		default:
			return nil, false
		}
	}
}

// uconstTypedef is the default typedef of an untyped constant — the
// type it takes without a coercing context.
func uconstTypedef(u *runtime.UConst) *runtime.TypeDef {
	if u == nil || u.V == nil {
		return nil
	}
	switch u.V.Kind() {
	case constant.Bool:
		return runtime.BasicTypedef("bool")
	case constant.String:
		return runtime.BasicTypedef("string")
	case constant.Int:
		if u.Rune {
			return runtime.BasicTypedef("rune")
		}
		return runtime.BasicTypedef("int")
	case constant.Float:
		return runtime.BasicTypedef("float64")
	case constant.Complex:
		return runtime.BasicTypedef("complex128")
	}
	return nil
}
