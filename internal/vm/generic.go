// Package vm is the minigo stack-machine interpreter: it runs the
// [bytecode.Chunk] code produced by [github.com/podhmo/minigo/internal/compile].
//
// The host creates a [VM] with its [Hooks] filled in — the engine services
// the VM needs, such as builtins and lazy materialization of package
// members. [VM.Call] invokes a function-like value and is the error
// boundary: script panics and traps come back as errors. A *VM implements
// [runtime.VMCaller], through which host builtins call back into the script.
//
// Each Call runs inside a script process that the `go` statement's
// goroutines share. By default the outermost Call opens the process and
// ends it on return, stopping goroutines still running; to keep one
// process across several Calls, hold it with [VM.EnsureProc] instead.
//
// The process reports a deadlock when all its goroutines are parked with
// nothing left to wake them. Host intrinsics that will call into the
// script later, such as timers, must report the pending callback, or the
// waiting process may be reported as deadlocked.
package vm

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"maps"

	"slices"
	"strconv"
	"strings"

	"github.com/podhmo/minigo/internal/bytecode"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/syntax"
)

// typedefOf unwraps references down to a *TypeDef, or nil.
func typedefOf(v runtime.Value) *runtime.TypeDef {
	for {
		if td, ok := v.(*runtime.TypeDef); ok {
			return td
		}
		if _, isGV := v.(*runtime.GoValue); isGV {
			// a host value is the peel's leaf — dereferencing a *T
			// box would mint an endless chain of pointee boxes.
			return nil
		}
		dv, ok := runtime.Deref(v)
		if !ok {
			return nil
		}
		v = dv
	}
}

// inferForFuncTarget instantiates an unbound generic function value when
// the target typedef is a func type whose signature teaches the missing
// binds. Anything unresolvable passes the value through unchanged — an
// unbound generic traps on use, matching the compile-total contract.
func (v *VM) inferForFuncTarget(x runtime.Value, td *runtime.TypeDef) (runtime.Value, error) {
	// a non-function value can never need instantiation — check before
	// peeling the target typedef so coercing plain values stays off
	// the Underlying path entirely.
	fn, wrap := funcTarget(x)
	if fn == nil || len(fn.TParams) == 0 || !hasUnbound(fn.TParams, fn.Binds) {
		return x, nil
	}
	u := v.peelNamed(td)
	if u == nil || u.Kind != runtime.KindFunc {
		return x, nil
	}
	sig := runtime.FuncTypeExpr(u)
	if sig == nil || v.H.ResolveType == nil {
		return x, nil
	}
	if fn.Decl == nil || fn.Decl.Type == nil {
		return x, nil
	}
	tset := map[string]bool{}
	for _, tp := range fn.TParams {
		if _, ok := fn.Binds[tp]; !ok {
			tset[tp] = true
		}
	}
	binds := map[string]runtime.Value{}
	for k, bv := range fn.Binds {
		binds[k] = bv
	}
	// the pattern is the callee's declared signature; the concrete side
	// is the target func type resolved in ITS own context.
	ctx := &runtime.TypeDef{Pkg: fn.Pkg, File: fn.File, Binds: binds}
	v.unifyFieldTypes(ctx, tset, binds, fn.Decl.Type.Params, sig.Params, u)
	v.unifyFieldTypes(ctx, tset, binds, fn.Decl.Type.Results, sig.Results, u)
	if len(binds) == len(fn.Binds) {
		return x, nil // the target signature taught nothing
	}
	if err := v.checkTArgs(ctx, fn.TParams, fn.TConstraints, binds); err != nil {
		return nil, err
	}
	inst := &runtime.Function{
		Pkg: fn.Pkg, File: fn.File, Decl: fn.Decl, Name: fn.Name,
		Recv: fn.Recv, PtrRecv: fn.PtrRecv,
		TParams: fn.TParams, TConstraints: fn.TConstraints,
		Binds: binds, Compile: fn.Compile,
	}
	switch w := wrap.(type) {
	case nil:
		return inst, nil
	case *runtime.Closure:
		return &runtime.Closure{Fn: inst, Upvals: w.Upvals}, nil
	case *runtime.BoundMethod:
		return &runtime.BoundMethod{Recv: w.Recv, Fn: inst}, nil
	}
	return inst, nil
}

// funcTarget unwraps a function-ish value to its *runtime.Function,
// reporting the wrapper to rebuild after instantiation.
func funcTarget(x runtime.Value) (*runtime.Function, runtime.Value) {
	switch t := x.(type) {
	case *runtime.Function:
		return t, nil
	case *runtime.Closure:
		return t.Fn, t
	case *runtime.BoundMethod:
		return t.Fn, t
	case *runtime.Named:
		if fn, w := funcTarget(t.V); fn != nil {
			if w == nil {
				return fn, t
			}
			// rebuild the inner wrapper under the Named tag lazily — a
			// named func value's generic params live on the function.
			return fn, w
		}
	}
	return nil, nil
}

// builtinTypeName reports whether name is a predeclared basic type —
// the names a conversion or var decl may tag a Named value with.
func builtinTypeName(name string) bool {
	switch name {
	case "int", "int64", "bool", "string", "error",
		"float32", "float64", "complex64", "complex128",
		"int8", "int16", "int32", "rune",
		"uint", "uint8", "byte", "uint16", "uint32", "uint64", "uintptr":
		return true
	}
	return false
}

// instantiate implements F[T, U] / T[Args] on generic functions and types;
// a non-generic base falls back to index lookup so `a[i]` and `F[T]` share
// one encoding. The site memo pins the (base, type-args) identity per
// instruction: a hit replays the result and skips instFuncKey/instTypeKey
// spelling plus the package-cache probe. The memo holds pointers only —
// it stores nothing when the base or an arg cannot compare by identity.
func (v *VM) instantiate(f *frame, base runtime.Value, targs []runtime.Value, pos token.Pos, site *bytecode.GlobalSite) runtime.Value {
	if dv, ok := runtime.Deref(base); ok {
		base = dv
	}
	for i, a := range targs {
		// `type A = B` is transparent everywhere: binds record the
		// canonical target so `T[Alias]` and `T[B]` spell and compare
		// the same instantiation (main.T[main.Int], never the alias).
		if atd, ok := a.(*runtime.TypeDef); ok {
			if u := v.peelAlias(atd); u != atd {
				targs[i] = u
			}
		}
	}
	var slot *instSiteSlot
	if site != nil {
		if s, ok := site.Cache.Load().(*instSiteSlot); ok && s.match(base, targs) {
			return s.out
		}
		if env, ok := instSiteEnv(base); ok && instSiteCacheable(targs) {
			slot = &instSiteSlot{base: base, env: env, targs: targs}
			if env != nil {
				// read the generation first: a redeclare during
				// dispatch leaves the slot stale on arrival, so the
				// next instantiate resolves again.
				slot.gen = env.Gen()
			}
		}
	}
	r := v.instantiateDispatch(f, base, targs, pos)
	if slot != nil {
		slot.out = r
		site.Cache.Store(slot)
	}
	return r
}

func (v *VM) instantiateDispatch(f *frame, base runtime.Value, targs []runtime.Value, pos token.Pos) runtime.Value {
	switch g := base.(type) {
	case *runtime.Function:
		if len(g.TParams) == 0 {
			return v.indexFallback(f, base, targs)
		}
		// a partial list (slices.Grow[S]) leaves the trailing params to
		// constraint/argument inference.
		if len(targs) > len(g.TParams) {
			f.trap("cannot instantiate %s: needs %d type arguments, got %d", g.Name, len(g.TParams), len(targs))
		}
		return v.instantiateFunc(f, g, targs)
	case *runtime.BoundMethod:
		// a generic method explicit instantiation: recv.M[T](...) — the
		// receiver's own type binds are kept, T binds the method's params.
		if len(g.Fn.TParams) == 0 {
			return v.indexFallback(f, base, targs)
		}
		if len(targs) != len(g.Fn.TParams) {
			f.trap("cannot instantiate %s: needs %d type arguments, got %d", g.Fn.Name, len(g.Fn.TParams), len(targs))
		}
		return &runtime.BoundMethod{Recv: g.Recv, Fn: v.instantiateFunc(f, g.Fn, targs)}
	case *runtime.BuiltinFunc:
		if g.GenFn == nil {
			return v.indexFallback(f, base, targs)
		}
		gen := g.GenFn
		inst := *g
		inst.GenFn = nil
		inst.Fn = func(vm runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			return gen(vm, targs, args)
		}
		return &inst
	case *runtime.TypeDef:
		if len(g.TParams) == 0 {
			return v.indexFallback(f, base, targs)
		}
		if len(targs) != len(g.TParams) {
			f.trap("cannot instantiate %s: needs %d type arguments, got %d", g.Name, len(g.TParams), len(targs))
		}
		key, ok := v.instTypeKey(f, g, targs)
		if ok {
			// an instantiated generic function re-spells its receiver's
			// type T[args] per call — the specialization depends only on
			// g's spec, binds and the arguments, so a hit skips
			// checkTArgs and specializeType (~KBs per call) alike.
			if r, hit := runtime.Specialized(g.Pkg, key); hit {
				return r
			}
		}
		binds := map[string]runtime.Value{}
		bindArgs(binds, g.TParams, targs)
		ctx := &runtime.TypeDef{Pkg: g.Pkg, File: g.File, Binds: binds}
		if err := v.checkTArgs(ctx, g.TParams, g.TConstraints, binds); err != nil {
			f.trapErr(err)
		}
		td := v.specializeType(f, g, targs)
		if ok {
			runtime.SetSpecialized(g.Pkg, key, td)
		}
		return td
	default:
		return v.indexFallback(f, base, targs)
	}
}

// instantiateFunc binds a generic function's own type parameters to the
// explicit type arguments — merging over binds already carried by the
// value (a generic method keeps its receiver's type binds). The result
// is cached per package like inferCached's: the instance depends only
// on g's declaration and binds and on the type arguments, so `Id[int]`
// evaluated in a loop reuses one Function (and so its compiled chunk)
// instead of re-binding and re-checking constraints on every call.
func (v *VM) instantiateFunc(f *frame, g *runtime.Function, targs []runtime.Value) *runtime.Function {
	if g.Pkg == nil || g.Decl == nil {
		return v.instantiateFuncUncached(f, g, targs)
	}
	key, ok := v.instFuncKey(g, targs)
	if !ok {
		return v.instantiateFuncUncached(f, g, targs)
	}
	if r, hit := runtime.Inferred(g.Pkg, key); hit {
		return r
	}
	// a failed constraint check traps out of here, so only checked
	// instances are recorded
	r := v.instantiateFuncUncached(f, g, targs)
	runtime.SetInferred(g.Pkg, key, r)
	return r
}

// typeIDArg returns td's canonical identity for an instance-cache key.
// ok is false when the engine cannot name the type — the uncached path
// runs instead.
func (v *VM) typeIDArg(td *runtime.TypeDef) (runtime.TypeID, bool) {
	if td == nil || v.H.TypeIDOf == nil {
		return "", false
	}
	tid := v.H.TypeIDOf(td)
	return tid, tid != "" && tid != "?"
}

// instBindsKey spells the binds a generic value already carries — one
// "name=TypeID" segment per bound parameter, sorted by name.
func (v *VM) instBindsKey(binds map[string]runtime.Value) (string, bool) {
	var b strings.Builder
	if !runtime.AppendTypeIDBindsKey(&b, binds, v.typeIDArg) {
		return "", false
	}
	return b.String(), true
}

// instFuncKey spells what instantiateFuncUncached reads: g's declaration
// plus, as TypeID segments, the binds it already carries (a generic
// method's receiver binds, a partial instantiation's earlier args) and
// each explicit type argument. It shares the inference cache's map, so
// the "inst" prefix keeps the two key spaces apart.
func (v *VM) instFuncKey(g *runtime.Function, targs []runtime.Value) (runtime.InstCacheKey, bool) {
	bk, ok := v.instBindsKey(g.Binds)
	if !ok {
		return runtime.InstCacheKey{}, false
	}
	var b strings.Builder
	b.WriteString("inst")
	b.WriteString(bk)
	for _, a := range targs {
		td, ok := a.(*runtime.TypeDef)
		if !ok {
			return runtime.InstCacheKey{}, false
		}
		tid, ok := v.typeIDArg(td)
		if !ok {
			return runtime.InstCacheKey{}, false
		}
		fmt.Fprintf(&b, "|t%s", tid)
	}
	for _, n := range g.OuterTParams {
		fmt.Fprintf(&b, "|o%s", n)
	}
	return runtime.InstCacheKey{Decl: g.Decl, Args: b.String()}, true
}

// instTypeKey spells what the TypeDef arm of instantiate reads: the
// generic's spec identity, its existing binds, each type argument, the
// resolved identity of every named constraint (a REPL redeclaration
// mints a different typedef, so a cached specialization never escapes a
// changed constraint) and — for a function-local generic — the
// enclosing instantiation's args, which specializeType folds into the
// type's identity. A typedef without a package/spec cannot key: the
// uncached path runs. Constraint names resolve under a binds-free ctx:
// the key needs their identity, not their element evaluation.
func (v *VM) instTypeKey(f *frame, g *runtime.TypeDef, targs []runtime.Value) (runtime.SpecKey, bool) {
	if g.Pkg == nil || g.Spec == nil {
		return runtime.SpecKey{}, false
	}
	bk, ok := v.instBindsKey(g.Binds)
	if !ok {
		return runtime.SpecKey{}, false
	}
	var b strings.Builder
	b.WriteString("instt")
	b.WriteString(bk)
	for _, a := range targs {
		td, ok := a.(*runtime.TypeDef)
		if !ok {
			return runtime.SpecKey{}, false
		}
		tid, ok := v.typeIDArg(td)
		if !ok {
			return runtime.SpecKey{}, false
		}
		fmt.Fprintf(&b, "|t%s", tid)
	}

	var ctx *runtime.TypeDef // ~1KB — reuse the VM's scratch typedef
	for i := 0; i < len(targs) && i < len(g.TConstraints); i++ {
		if constraintBase(g.TConstraints[i]) == nil {
			continue
		}
		if ctx == nil {
			if v.keyCtx == nil {
				v.keyCtx = &runtime.TypeDef{}
			}
			ctx = v.keyCtx
		}
		ctx.Pkg, ctx.File = g.Pkg, g.File
		ct := v.constraintType(ctx, g.TConstraints[i])
		if ct == nil {
			continue
		}
		tid, ok := v.typeIDArg(ct)
		if !ok {
			return runtime.SpecKey{}, false
		}
		fmt.Fprintf(&b, "|c%s", tid)
	}
	if g.Local {
		names, args := v.outerTypeArgs(f)
		for i, bv := range args {
			td := typedefOf(bv)
			if td == nil {
				return runtime.SpecKey{}, false
			}
			tid, ok := v.typeIDArg(td)
			if !ok {
				return runtime.SpecKey{}, false
			}
			fmt.Fprintf(&b, "|o%s=%s", names[i], tid)
		}
	}
	return runtime.SpecKey{Spec: g.Spec, Args: b.String()}, true
}

func (v *VM) instantiateFuncUncached(f *frame, g *runtime.Function, targs []runtime.Value) *runtime.Function {
	binds := map[string]runtime.Value{}
	for k, bv := range g.Binds {
		binds[k] = bv
	}
	bindArgs(binds, g.TParams, targs)
	ctx := &runtime.TypeDef{Pkg: g.Pkg, File: g.File, Binds: binds}
	if len(targs) < len(g.TParams) {
		tset := map[string]bool{}
		for _, t := range g.TParams[len(targs):] {
			if _, ok := binds[t]; !ok {
				tset[t] = true
			}
		}
		v.inferCoreTypes(ctx, tset, binds, g.TParams, g.TConstraints)
	}
	complete := true
	for _, t := range g.TParams {
		if _, ok := binds[t]; !ok {
			complete = false
		}
	}
	// still-unbound params are inferred (and checked) at the call
	if complete {
		if err := v.checkTArgs(ctx, g.TParams, g.TConstraints, binds); err != nil {
			f.trapErr(err)
		}
	}
	return &runtime.Function{
		Pkg: g.Pkg, File: g.File, Decl: g.Decl, Name: g.Name,
		Recv: g.Recv, PtrRecv: g.PtrRecv,
		TParams: g.TParams, TConstraints: g.TConstraints,
		Binds: binds, Compile: g.Compile, OuterTParams: g.OuterTParams,
	}
}

// indexFallback applies plain index semantics when the [..] was not a
// generic instantiation after all (single index only).
func (v *VM) indexFallback(f *frame, base runtime.Value, targs []runtime.Value) runtime.Value {
	if len(targs) != 1 {
		f.trap("cannot index %T with %d indices", base, len(targs))
	}
	return v.index(f, base, targs[0])
}

// outerTypeArgs collects the type arguments of the generic instantiation
// enclosing f's frame, in declaration order — covering literals that
// close over a generic function via their OuterTParams. Local type decls
// and local-generic instantiations fold these into the type's identity.
func (v *VM) outerTypeArgs(f *frame) (names []string, args []runtime.Value) {
	if f == nil || f.fn == nil {
		return nil, nil
	}
	for _, tp := range runtime.OuterParamNames(f.fn) {
		bv, ok := f.fn.Binds[tp]
		if !ok {
			continue
		}
		names = append(names, tp)
		args = append(args, bv)
	}
	return names, args
}

// outerTypedef folds the enclosing instantiation's type args onto td —
// OpLocalType's wrap, shared with resolveArgHints: a deferred-type
// resolution bypasses OpLocalType, but a function-local decl's
// identity (`main.L[int]`) and spelling need the same outer args. A
// typedef that IS a bound type argument — T resolved to a concrete
// type like the function-local `large` bound by f[large] — is the
// final type already: folding this instantiation's args onto it
// invents `large[large·1]` where gc asserts to `large`. Resolved
// binds and OuterArgs stay Local-only: named identity compares
// Binds, so folding them onto a package-level typedef would invent a
// different type.
func (v *VM) outerTypedef(f *frame, td *runtime.TypeDef) *runtime.TypeDef {
	if f == nil || f.fn == nil || len(f.fn.Binds) == 0 {
		return td
	}
	// a local declaration is a new typedef each time it runs
	if !td.Local {
		if inst := f.fn.OuterTyp(td); inst != nil {
			return inst
		}
	}
	names, outer := v.outerTypeArgs(f)
	if len(outer) == 0 {
		return td
	}
	for _, bv := range outer {
		if runtime.TypIdentical(typedefOf(bv), td) {
			return td
		}
	}
	clone := runtime.CloneUncached(td)
	clone.OuterSpell = outer
	if td.Local {
		binds := map[string]runtime.Value{}
		for k, bv := range td.Binds {
			binds[k] = bv
		}
		// resolved args beat compile placeholders
		bindArgs(binds, names, outer)
		clone.OuterArgs = outer
		clone.Binds = binds
		clone.LocalTypes = maps.Clone(td.LocalTypes)
		clone.LocalTypes[td.Name] = clone
		return clone
	}
	return f.fn.SetOuterTyp(td, clone)
}

// bindArgs folds a parallel name/argument list into binds in
// declaration order; names past len(args) stay unbound (a compile-time
// placeholder survives). Callers trap on arity before binding, so the
// guard only covers unchecked internal paths.
func bindArgs(binds map[string]runtime.Value, names []string, args []runtime.Value) {
	for i, n := range names {
		if i < len(args) {
			binds[n] = args[i]
		}
	}
}

// specializeType clones a generic typedef with its methods re-bound to the
// concrete type arguments. A function-local generic instantiating inside
// a generic function captures the enclosing type arguments too — they are
// part of the closure type's identity and render in hostbridge.Type.String
// as `pkg.T[outerArgs;ownArgs]`.
func (v *VM) specializeType(f *frame, g *runtime.TypeDef, targs []runtime.Value) *runtime.TypeDef {
	binds := map[string]runtime.Value{}
	var outer []runtime.Value
	if g.Local {
		names, args := v.outerTypeArgs(f)
		bindArgs(binds, names, args)
		outer = args
	}
	bindArgs(binds, g.TParams, targs)
	td := &runtime.TypeDef{
		Pkg: g.Pkg, Name: g.Name, File: g.File, Spec: g.Spec, Kind: g.Kind,
		Fields: g.Fields, FTags: g.FTags, Anon: g.Anon, TParams: g.TParams,
		TConstraints: g.TConstraints, Binds: binds,
		MReqs: g.MReqs, IEmbeds: g.IEmbeds,
		EmbedSpecs: g.EmbedSpecs, EmbedIdx: g.EmbedIdx, Embeds: g.Embeds,
		LocalTypes: g.LocalTypes, Elem: g.Elem, HostNew: g.HostNew,
		Local: g.Local, Gen: g.Gen, OuterArgs: outer,
	}
	if len(g.Methods) > 0 {
		td.Methods = make(map[string]*runtime.Function, len(g.Methods))
		for name, m := range g.Methods {
			binds := map[string]runtime.Value{}
			for k, bv := range m.Binds {
				binds[k] = bv
			}
			bindArgs(binds, g.TParams, targs)
			// the receiver may rename the type's parameters — `func (l
			// List[E])` on `type List[T]` scopes E in the method body, so
			// the receiver's own names bind to the same arguments.
			for i, rp := range recvTypeParamNames(m.Decl) {
				if rp == "_" {
					continue // `_` names no parameter to bind
				}
				if i < len(targs) {
					binds[rp] = targs[i]
				}
			}
			td.Methods[name] = &runtime.Function{
				Pkg: m.Pkg, File: m.File, Decl: m.Decl, Name: m.Name,
				Recv: m.Recv, PtrRecv: m.PtrRecv,
				TParams: m.TParams, TConstraints: m.TConstraints,
				Binds: binds, Compile: m.Compile,
			}
		}
	}
	// M4-3d: the instantiated descriptor is canonical — two mints of the
	// same instantiation are the same pointer.
	return v.internTypedef(td)
}

// recvTypeParamNames extracts the type parameter names a method receiver
// declares — `func (l List[E, F])` yields [E, F]. The ordered walk lives
// in syntax.RecvTypeParamNames, which also peels pointer/paren wrappers
// so `(p *Pair[A])` binds A like the inspect package already did.
// Non-generic receivers yield nil.
func recvTypeParamNames(d *ast.FuncDecl) []string {
	if d == nil || d.Recv == nil {
		return nil
	}
	return syntax.RecvTypeParamNames(d.Recv)
}

// instantiateType resolves the T of T[Args] and each argument typedef,
// then instantiates through the VM's generic binder.
func (s *specialCtx) instantiateType(e ast.Expr, x ast.Expr, argExprs []ast.Expr) (*runtime.TypeDef, error) {
	base, err := s.Resolve(x)
	if err != nil {
		return nil, err
	}
	targs := make([]runtime.Value, len(argExprs))
	for i, a := range argExprs {
		td, err := s.ResolveType(a)
		if err != nil {
			return nil, err
		}
		targs[i] = td
	}
	iv := s.v.instantiate(s.f, base, targs, e.Pos(), nil)
	td, ok := iv.(*runtime.TypeDef)
	if !ok {
		return nil, s.Errorf(e, "%s is not a type", s.Format(e))
	}
	return td, nil
}

// hasUnbound reports whether any of the given type params lacks a bind.
func hasUnbound(tparams []string, binds map[string]runtime.Value) bool {
	for _, tp := range tparams {
		if _, ok := binds[tp]; !ok {
			return true
		}
	}
	return false
}

// inferCached is inferBinds behind a per-package cache. Inference reads
// only the callee and, per argument, either the untyped constant it
// carries or the typedef it unifies against (the static type, else the
// value's), so a call with the same callee and argument types reuses
// the instance — every inferred call minted a fresh Function and binds
// map before.
func (v *VM) inferCached(fn *runtime.Function, args []runtime.Value, statics []*runtime.TypeDef, spreadTd *runtime.TypeDef) (*runtime.Function, error) {
	if fn.Pkg == nil || fn.Decl == nil {
		return v.inferBinds(fn, args, statics, spreadTd)
	}
	key, ok := v.inferKey(fn, args, statics, spreadTd)
	if !ok {
		return v.inferBinds(fn, args, statics, spreadTd)
	}
	if r, hit := runtime.Inferred(fn.Pkg, key); hit {
		return r, nil
	}
	r, err := v.inferBinds(fn, args, statics, spreadTd)
	if err == nil {
		runtime.SetInferred(fn.Pkg, key, r)
	}
	return r, err
}

// inferKey spells what inferBinds reads as TypeID segments: the callee's
// declaration and existing binds, then per argument either the untyped
// constant payload it carries or the TypeID of the typedef it unifies
// against (the static type, else the value's). Identities, not
// addresses — two mints of one type hit the same instance.
func (v *VM) inferKey(fn *runtime.Function, args []runtime.Value, statics []*runtime.TypeDef, spreadTd *runtime.TypeDef) (runtime.InstCacheKey, bool) {
	bk, ok := v.instBindsKey(fn.Binds)
	if !ok {
		return runtime.InstCacheKey{}, false
	}
	var b strings.Builder
	b.WriteString(bk)
	for i, a := range args {
		b.WriteString("|a")
		if v.untypedConstArg(a) {
			// a constant joins the bind by kind and representability,
			// so its exact value is part of the key
			u, _ := constPayload(a)
			fmt.Fprintf(&b, "c%d:%t:%s", u.V.Kind(), u.Rune, u.V.ExactString())
			if n, isN := a.(*runtime.Named); isN && n.Typ != nil {
				tid, ok := v.typeIDArg(n.Typ)
				if !ok {
					return runtime.InstCacheKey{}, false
				}
				fmt.Fprintf(&b, ":%s", tid)
			}
			continue
		}
		if uninstantiated(a) != nil {
			return runtime.InstCacheKey{}, false
		}
		conc := staticAt(statics, i)
		if conc == nil {
			conc = v.argTypedef(a)
		}
		if conc == nil {
			b.WriteByte('_')
			continue
		}
		tid, ok := v.typeIDArg(conc)
		if !ok {
			return runtime.InstCacheKey{}, false
		}
		b.WriteString(string(tid))
	}
	if spreadTd != nil {
		tid, ok := v.typeIDArg(spreadTd)
		if !ok {
			return runtime.InstCacheKey{}, false
		}
		fmt.Fprintf(&b, "|spread:%s", tid)
	}
	return runtime.InstCacheKey{Decl: fn.Decl, Args: b.String()}, true
}

// inferBinds binds a generic function's unbound type parameters from the
// runtime argument types — `Id(40)` infers T=int the way v1's heuristic
// did, and (Go 1.27) deeper param shapes infer structurally: `f func(E) R`
// against a func(int) string argument binds R=string. A method's receiver
// occupies args[0]; its own type binds (from the receiver type's
// instantiation) are kept, only the method's type params infer. Params
// that stay unbound resolve to a run-time trap on use, matching the
// compiler-is-total contract.
func (v *VM) inferBinds(fn *runtime.Function, args []runtime.Value, statics []*runtime.TypeDef, spreadTd *runtime.TypeDef) (*runtime.Function, error) {
	if fn.Decl == nil || fn.Decl.Type == nil || fn.Decl.Type.Params == nil {
		return fn, nil
	}
	tset := map[string]bool{}
	for _, t := range fn.TParams {
		if _, ok := fn.Binds[t]; !ok {
			tset[t] = true
		}
	}
	if len(tset) == 0 {
		return fn, nil
	}
	binds := map[string]runtime.Value{}
	for k, bv := range fn.Binds {
		binds[k] = bv
	}
	// ctx resolves named type expressions in the callee's own scope — its
	// package, file imports and binds so far.
	ctx := &runtime.TypeDef{Pkg: fn.Pkg, File: fn.File, Binds: binds}
	// Untyped-constant args never pin a type parameter: a constant
	// converts to whatever the bind ends up as, so it only joins the
	// bind through the common default afterward (`bar(0, f[T])` binds
	// T via f[T], and `g('a', 2.3)` joins at float64 rather than
	// letting 'a' pin P=rune).
	constArgs := map[string][]runtime.Value{}
	// a generic function passed without type arguments has no type yet;
	// it is inferred together with fn's parameters below
	var genArgs []genericArg
	unify := func(et ast.Expr, pos int) {
		if g := uninstantiated(args[pos]); g != nil {
			genArgs = append(genArgs, genericArg{pat: et, fn: g})
			return
		}
		v.unifyType(ctx, tset, binds, constArgs, et, args[pos], staticAt(statics, pos))
	}
	pos := 0
	if fn.Decl.Recv != nil {
		pos = 1 // args[0] is the receiver; declared params exclude it
	}
	for _, field := range fn.Decl.Type.Params.List {
		n := len(field.Names)
		if n == 0 {
			n = 1
		}
		et := field.Type
		variadic := false
		if el, ok := et.(*ast.Ellipsis); ok {
			et = el.Elt
			variadic = true
		}
		for i := 0; i < n; i++ {
			if pos >= len(args) {
				break
			}
			unify(et, pos)
			pos++
		}
		// ...T consumes all remaining args; the first arg that yields a
		// typedef wins the binding.
		for variadic && pos < len(args) {
			unify(et, pos)
			pos++
		}
		if variadic && spreadTd != nil {
			// `Sum(n...)` spreads n's elements away, but the slice's
			// declared element type still teaches the bind — a nil or
			// empty []int expands to zero args yet infers T=int.
			v.unifyTypeDef(ctx, tset, binds, et, spreadTd)
		}
	}
	// Core-type inference runs before the constants' defaults, like
	// Go's: in `has([]uint8{0}, 0)` with `S ~[]E`, S teaches E=uint8,
	// and the constant 0 then converts to it instead of pinning E=int.
	v.inferCoreTypes(ctx, tset, binds, fn.TParams, fn.TConstraints)
	v.inferGenericArgs(ctx, tset, binds, fn, genArgs)
	// Deferred untyped-constant contributors now bind their tparam to
	// the widest kind's default type ('a' + 2.3 → float64, 3 + 'a' →
	// rune). A tparam already bound by a real-typed argument keeps that
	// bind; its constants convert at the call.
	for name, cs := range constArgs {
		if _, ok := binds[name]; ok {
			continue
		}
		td, ok := v.commonConstTypedef(cs)
		if !ok {
			return nil, fmt.Errorf("cannot infer %s: untyped constant arguments do not join", name)
		}
		if td != nil {
			binds[name] = td
		}
	}
	v.inferCoreTypes(ctx, tset, binds, fn.TParams, fn.TConstraints)
	v.inferGenericArgs(ctx, tset, binds, fn, genArgs)
	if len(binds) == len(fn.Binds) {
		return fn, nil // nothing inferred
	}
	if err := v.checkTArgs(ctx, fn.TParams, fn.TConstraints, binds); err != nil {
		return nil, err
	}
	return &runtime.Function{
		Pkg: fn.Pkg, File: fn.File, Decl: fn.Decl, Name: fn.Name,
		Recv: fn.Recv, PtrRecv: fn.PtrRecv,
		TParams: fn.TParams, TConstraints: fn.TConstraints,
		Binds: binds, Compile: fn.Compile,
	}, nil
}

// genericArg is a generic function passed without all of its type
// arguments, and the declared type of the parameter it is passed to.
type genericArg struct {
	pat ast.Expr
	fn  *runtime.Function
}

// uninstantiated returns the generic function x holds when some of its
// type parameters have no argument yet, else nil.
func uninstantiated(x runtime.Value) *runtime.Function {
	fn, ok := x.(*runtime.Function)
	if !ok || fn.Decl == nil || fn.Decl.Recv != nil {
		return nil
	}
	for _, t := range fn.TParams {
		if _, ok := fn.Binds[t]; !ok {
			return fn
		}
	}
	return nil
}

// inferGenericArgs infers fn's type parameters together with those of the
// generic functions passed to it. In `Map(seq, ToPtr)`, with
// `Map[T, R any](seq Seq[T], f func(T) R)` and `ToPtr[T any](x T) *T`, seq
// gives Map's T, that gives ToPtr's T, and ToPtr's result gives R.
func (v *VM) inferGenericArgs(ctx *runtime.TypeDef, tset map[string]bool, binds map[string]runtime.Value, fn *runtime.Function, gens []genericArg) {
	if len(gens) == 0 {
		return
	}
	for before := -1; before != len(binds); {
		before = len(binds)
		for _, g := range gens {
			v.unifyGenericArg(ctx, tset, binds, g)
		}
		v.inferCoreTypes(ctx, tset, binds, fn.TParams, fn.TConstraints)
	}
}

func (v *VM) unifyGenericArg(ctx *runtime.TypeDef, tset map[string]bool, binds map[string]runtime.Value, g genericArg) {
	pat, ok := ast.Unparen(g.pat).(*ast.FuncType)
	if !ok {
		return
	}
	abinds := maps.Clone(g.fn.Binds)
	if abinds == nil {
		abinds = map[string]runtime.Value{}
	}
	aset := map[string]bool{}
	for _, t := range g.fn.TParams {
		if _, ok := abinds[t]; !ok {
			aset[t] = true
		}
	}
	actx := &runtime.TypeDef{Pkg: g.fn.Pkg, File: g.fn.File, Binds: abinds}
	sig := g.fn.Decl.Type
	teach := func(from *runtime.TypeDef, fromParams []string, fromSig *ast.FuncType, to *runtime.TypeDef, toSet map[string]bool, toSig *ast.FuncType) {
		inf := v.inferer()
		params := &runtime.TypeDef{TParams: fromParams, Binds: from.Binds}
		pair := func(ffl, tfl *ast.FieldList) {
			ts := syntax.FieldTypes(tfl)
			for i, t := range syntax.FieldTypes(ffl) {
				if i >= len(ts) || mentionsUnbound(t, params) {
					continue
				}
				if td, err := inf.ResolveOperand(from, t); err == nil && td != nil {
					inf.UnifyDef(to, toSet, to.Binds, ts[i], td)
				}
			}
		}
		pair(fromSig.Params, toSig.Params)
		pair(fromSig.Results, toSig.Results)
	}
	teach(ctx, slices.Collect(maps.Keys(tset)), pat, actx, aset, sig)
	v.inferCoreTypes(actx, aset, abinds, g.fn.TParams, g.fn.TConstraints)
	teach(actx, g.fn.TParams, sig, ctx, tset, pat)
}

// inferCoreTypes is Go's constraint type inference: a bound parameter
// whose constraint has a core type (`Map ~map[K]V`, `S ~[]E`) teaches the
// parameters that core type mentions — maps.Values(m) learns K and V
// from Map. It repeats while a round binds something new.
func (v *VM) inferCoreTypes(ctx *runtime.TypeDef, tset map[string]bool, binds map[string]runtime.Value, tparams []string, cons []ast.Expr) {
	v.inferer().CoreTypes(ctx, tset, binds, tparams, cons)
}

// unifyType learns type-argument binds by walking a parameter's declared
// type expression (the pattern, which may mention tparams) alongside the
// argument's runtime type. tset holds the tparam names still unbound;
// inferred binds land in binds. Everything is best-effort: mismatched or
// unsupported shapes simply teach nothing, and already-bound tparams are
// not re-bound (no consistency check — approximation).
func (v *VM) unifyType(ctx *runtime.TypeDef, tset map[string]bool, binds map[string]runtime.Value, constArgs map[string][]runtime.Value, pat ast.Expr, arg runtime.Value, static *runtime.TypeDef) {
	// An untyped-constant argument defers its bind: the constant
	// converts to whatever the type parameter becomes, so it must not
	// win the first-come binding over real-typed arguments.
	if id, ok := pat.(*ast.Ident); ok && tset[id.Name] && v.untypedConstArg(arg) {
		constArgs[id.Name] = append(constArgs[id.Name], arg)
		return
	}
	// Go infers T from the argument's static type, so a declared typedef
	// from the call site wins over the value's dynamic one — `id(e)`
	// with `var e error` binds T=error even when e holds *errorString.
	conc := static
	if conc == nil {
		conc = v.argTypedef(arg)
	}
	if conc == nil {
		return
	}
	v.unifyTypeDef(ctx, tset, binds, pat, conc)
}

func staticAt(statics []*runtime.TypeDef, i int) *runtime.TypeDef {
	if i >= 0 && i < len(statics) {
		return statics[i]
	}
	return nil
}

func (v *VM) unifyTypeDef(ctx *runtime.TypeDef, tset map[string]bool, binds map[string]runtime.Value, pat ast.Expr, conc *runtime.TypeDef) {
	v.inferer().UnifyDef(ctx, tset, binds, pat, conc)
}

// inferer exposes the runtime-side unification with this VM's own
// resolution: declared-chain peel, element typedefs through the
// frame's locals and host stamps (interned so a host element binds by
// identity), and type-expr resolution through the engine hook.
func (v *VM) inferer() *runtime.Inferer {
	return &runtime.Inferer{
		Underlying: v.peelNamed,
		PeelAlias:  v.peelAlias,
		ElemOf: func(td *runtime.TypeDef) *runtime.TypeDef {
			et := v.elemTypedef(v.topFrame(), td)
			if et == nil {
				// element named by a type the typedef cannot resolve —
				// a function-local `type` decl, say — falls back to the
				// element evidence argTypedef lifted off the value.
				et = td.Elem
			}
			if et != nil {
				et = v.internTypedef(et)
			}
			return et
		},
		ResolveType: v.H.ResolveType,
		MethodSigs: func(td *runtime.TypeDef) map[string]*runtime.Function {
			if v.H.TypeMethodInfoOf == nil {
				return nil
			}
			ms, err := v.H.TypeMethodInfoOf(td, true)
			if err != nil || ms == nil {
				return nil
			}
			return ms.Funcs
		},
	}
}

// resolveOperandType resolves a type expression inside conc's own type.
func (v *VM) resolveOperandType(conc *runtime.TypeDef, x ast.Expr) (*runtime.TypeDef, error) {
	return v.inferer().ResolveOperand(conc, x)
}

// unifyFieldTypes zips two flattened field lists (params or results):
// each declared type expr on the pattern side unifies against the
// resolved typedef on the concrete side. A pattern `...T` pairs with
// either `...U` or `[]U`.
func (v *VM) unifyFieldTypes(ctx *runtime.TypeDef, tset map[string]bool, binds map[string]runtime.Value, pat, conc *ast.FieldList, concCtx *runtime.TypeDef) {
	v.inferer().UnifyFields(ctx, tset, binds, pat, conc, concCtx)
}

// argTypedef is typeOfValue enriched for inference: stamped container
// typedefs pass through, pointers remember the pointee typedef, and
// function values carry their signature AST so `func(E) R`-shaped
// patterns can unify position-by-position.
func (v *VM) argTypedef(x runtime.Value) *runtime.TypeDef {
	return v.argTypedefDepth(x, 0)
}

// argTypedefDepth is argTypedef that stops where a value contains itself,
// as `s[0] = s` makes a []any do, like [VM.typeOfValueDepth].
func (v *VM) argTypedefDepth(x runtime.Value, depth int) *runtime.TypeDef {
	if depth >= maxTyperefDepth {
		return refDeclTyp(x)
	}
	switch xv := x.(type) {
	case *runtime.Slice:
		// a resolvable static element type wins over the first
		// element's dynamic one — `[]Node{&A{}}` binds N=Node,
		// not *A (Go infers from the static type).
		var ev *runtime.TypeDef
		if xv.Typ != nil {
			ev = v.elemTypedef(nil, xv.Typ)
		}
		if ev == nil && xv.Len() > 0 && !xv.Virtual() {
			// the first element's own typedef is kept as Elem evidence —
			// elements of a function-local named type resolve nowhere else.
			ev = v.argTypedefDepth(xv.Elem(0), depth+1)
		}
		if xv.Typ != nil {
			td := runtime.CloneUncached(xv.Typ)
			td.Elem = ev
			return td
		}
		return &runtime.TypeDef{Kind: runtime.KindSlice, Elem: ev}
	case *runtime.Map:
		if xv.Typ != nil {
			return xv.Typ
		}
		return &runtime.TypeDef{Kind: runtime.KindMap}
	case *runtime.Chan:
		if xv.Typ != nil {
			return xv.Typ
		}
		return &runtime.TypeDef{Kind: runtime.KindChan}
	case *runtime.Cell:
		// a pointer: Elem records the pointee typedef — Anon cannot name
		// it without the variable's declaration. Prefer the cell's
		// declared type over the stored value's: `var l0 L0` inside a
		// generic instantiation holds the outer-args clone, so `&l0`
		// spells `*main.L0[int]` like gc.
		pt := xv.DeclaredTyp()
		if pt == nil {
			pt = v.argTypedefDepth(xv.Elem, depth+1)
		}
		return &runtime.TypeDef{Kind: runtime.KindPointer, Elem: pt}
	case *runtime.FieldRef, *runtime.IndexRef:
		if dv, ok := runtime.Deref(x); ok {
			return &runtime.TypeDef{Kind: runtime.KindPointer, Elem: v.argTypedefDepth(dv, depth+1)}
		}
		return &runtime.TypeDef{Kind: runtime.KindPointer}
	case *runtime.GoValue:
		// a host error yields no typedef of its own, but every
		// statically-typed way it reaches a generic call declares the
		// param `error` — `errors.New`'s result type, `var e error`,
		// an `any` element's only usable bind. gc infers T=error at
		// those sites; binding error here keeps `kind(errors.New("e"))`
		// and range-var calls from leaving T unbound.
		if _, isErr := xv.V.(error); isErr {
			return v.builtinTypedef("error")
		}
		// a host named basic binds its source twin's typedef when the
		// script imports that package ([Hooks.HostTwin]): Go sees one
		// type, so eq(fi.Mode().Type(), fs.ModeDir) binds T=fs.FileMode
		// and the source constant still assigns to the second param.
		if _, rt, ok := runtime.HostNamedScalar(xv); ok && v.H.HostTwin != nil {
			if twin := v.H.HostTwin(rt); twin != nil {
				return twin
			}
		}
		if td := v.typeOfValue(x); td != nil {
			return td
		}
		// other host values — *strings.Reader, *csv.Reader — carry no
		// typedef either, so synthesize one from the reflect type: gc
		// binds T=*strings.Reader at this call site, and the typedef
		// only has to pin T (spell through DisplayName, satisfy the
		// constraint check), not type-check members.
		return v.hostTypedefOf(hostbridge.TypeOf(xv.V))
	case *runtime.Function, *runtime.Closure, *runtime.BoundMethod, *runtime.BuiltinFunc:
		return v.funcTypedefOf(x)
	}
	td := v.typeOfValue(x)
	if td == nil && v.H.HostTwin != nil {
		// a raw host scalar (a time.Duration a host call returned)
		// binds its bound typedef, like the boxed case above.
		if _, rt, ok := runtime.HostNamedPayload(x); ok {
			return v.H.HostTwin(rt)
		}
	}
	return td
}

// internTypedef routes a synthesized typedef through the session's
// intern table (M4-3c): every path minting the same type returns the
// same pointer, so pointer equality is a correct same-type check. A
// nil hook passes the descriptor through uninterned.
func (v *VM) internTypedef(td *runtime.TypeDef) *runtime.TypeDef {
	if td == nil || v.H.InternTypedef == nil {
		return td
	}
	return v.H.InternTypedef(td)
}

// hostTypedefOf synthesizes a typedef from a host value's reflect type
// for generic inference. Named types spell `pkg.Name` (predeclared
// names resolve to the builtin typedef) and carry a HostNew like the
// bound host typedefs — the method-set walk reads the boxed type's
// reflect set, so `kind[T io.Reader]` sees *strings.Reader's methods
// and the constraint check passes. Composites wrap the element so a
// `*T`/`[]T` host value binds the same-shaped T. The result is the
// session's canonical descriptor (M4-3c).
func (v *VM) hostTypedefOf(rt hostbridge.Type) *runtime.TypeDef {
	if td := v.hostTds[rt]; td != nil {
		return td // rt's own element walk came back to it: type Tree []Tree
	}
	return v.internTypedef(v.hostTypedefOfNew(rt))
}

// hostArrayTypeExpr keeps a host array's exact length even when the array
// type itself is named (AnonExprOf would answer the name before walking
// the shape). The element expression is descriptive only; Elem carries
// the resolved element identity.
func hostArrayTypeExpr(rt hostbridge.Type) *ast.ArrayType {
	return &ast.ArrayType{
		Len: &ast.BasicLit{Kind: token.INT, Value: strconv.Itoa(rt.Len())},
		Elt: hostbridge.AnonExprOf(rt.Elem()),
	}
}

func (v *VM) hostTypedefOfNew(rt hostbridge.Type) *runtime.TypeDef {
	if rt == nil {
		return nil
	}
	if rt.Name() != "" {
		// only a predeclared name (PkgPath=="") is the builtin typedef —
		// a host `type error struct{...}` in a real package is not `error`.
		if rt.PkgPath() == "" {
			if td := v.builtinTypedef(rt.Name()); td != nil {
				return td
			}
		}
		td := &runtime.TypeDef{Name: rt.String(), Kind: hostbridge.HostNamedKind(rt)}
		switch rt.Kind() {
		case hostbridge.KindFunc:
			// carry the declared signature, like the unnamed walk —
			// generic inference reads the FuncType to bind tparams.
			if ft := v.reflectFuncTypedef(rt); ft != nil {
				td.Anon = ft.Anon
			}
		case hostbridge.KindSlice, hostbridge.KindArray, hostbridge.KindChan, hostbridge.KindMap, hostbridge.KindPointer:
			if v.hostTds == nil {
				v.hostTds = map[hostbridge.Type]*runtime.TypeDef{}
			}
			v.hostTds[rt] = td
			td.Elem = v.hostTypedefOf(rt.Elem())
			delete(v.hostTds, rt)
			if rt.Kind() == hostbridge.KindArray {
				td.Anon = hostArrayTypeExpr(rt)
			}
		}
		// a HostNew box like the bound typedefs' — reflect.New hands
		// the pointer-shaped host value the method-set walk reads.
		td.HostNew = func() any { return hostbridge.NewRV(rt).Interface() }
		return td
	}
	switch rt.Kind() {
	case hostbridge.KindPointer:
		return &runtime.TypeDef{Kind: runtime.KindPointer, Elem: v.hostTypedefOf(rt.Elem())}
	case hostbridge.KindSlice:
		return &runtime.TypeDef{Kind: runtime.KindSlice, Elem: v.hostTypedefOf(rt.Elem())}
	case hostbridge.KindArray:
		return &runtime.TypeDef{Kind: runtime.KindArray, Elem: v.hostTypedefOf(rt.Elem()), Anon: hostArrayTypeExpr(rt)}
	case hostbridge.KindMap:
		return &runtime.TypeDef{Kind: runtime.KindMap, Elem: v.hostTypedefOf(rt.Elem())}
	case hostbridge.KindChan:
		return &runtime.TypeDef{Kind: runtime.KindChan, Elem: v.hostTypedefOf(rt.Elem())}
	case hostbridge.KindFunc:
		// the same signature walk host builtins use — an unnamed
		// func argument still teaches inference its declared shape.
		if td := v.reflectFuncTypedef(rt); td != nil {
			return td
		}
	}
	// keep the reflect type on the minted descriptor: with no name the
	// spelling is all the intern table could key on, and a HostIdent
	// keys it canonically (host:<pkgpath>:<name>, or the unnamed
	// composite's path-based key) — no hollow name-only descriptor.
	return &runtime.TypeDef{Name: rt.String(), HostIdent: rt}
}

// funcTypedefOf is the func-value typedef shared by argTypedef and
// typeOfValue: a declared signature via FuncSigOf, a host builtin's
// adapted signature reflected into a synthesized FuncType (so generic
// inference binds tparams from `mapper(s, strconv.Itoa)`-style
// arguments and `any(f1) == any(f2)` pairs on identical signatures),
// or a bare KindFunc when neither is resolvable.
func (v *VM) funcTypedefOf(x runtime.Value) *runtime.TypeDef {
	switch xv := x.(type) {
	case *runtime.Function, *runtime.Closure, *runtime.BoundMethod:
		if td := runtime.FuncTypeOf(x); td != nil {
			return td
		}
		return &runtime.TypeDef{Kind: runtime.KindFunc}
	case *runtime.BuiltinFunc:
		if xv.Typ != nil {
			return xv.Typ
		}
		if rt := hostbridge.TypeOf(xv.Target); rt != nil && rt.Kind() == hostbridge.KindFunc {
			if td := v.reflectFuncTypedef(rt); td != nil {
				return td
			}
		}
		return &runtime.TypeDef{Kind: runtime.KindFunc}
	}
	return nil
}

// reflectFuncTypedef synthesizes a FuncType typedef from a reflected Go
// signature so host functions without declared ASTs can still teach
// generic inference — `strconv.Itoa`'s `func(int) string` binds T in
// `mapper[F, T]([]F, func(F) T)`. Any component type the translator
// cannot render conservatively aborts the whole signature (unifying on a
// partial shape would bind tparams wrongly).
func (v *VM) reflectFuncTypedef(rt hostbridge.Type) *runtime.TypeDef {
	params := &ast.FieldList{}
	for i := 0; i < rt.NumIn(); i++ {
		e := reflectTypeExpr(rt.In(i))
		if e == nil {
			return nil
		}
		params.List = append(params.List, &ast.Field{Type: e})
	}
	results := &ast.FieldList{}
	for i := 0; i < rt.NumOut(); i++ {
		e := reflectTypeExpr(rt.Out(i))
		if e == nil {
			return nil
		}
		results.List = append(results.List, &ast.Field{Type: e})
	}
	return &runtime.TypeDef{
		Kind: runtime.KindFunc,
		Anon: &ast.FuncType{Params: params, Results: results},
	}
}

// reflectTypeExpr renders a reflected Go type as the AST a comparable
// source declaration would have had — basic names, pointer, slice,
// array, map and chan shapes, empty interface and error. Named or
// structural types return nil: spelling them from reflect would fabricate
// a name the caller's file never declared.
func reflectTypeExpr(rt hostbridge.Type) ast.Expr {
	switch rt.Kind() {
	case hostbridge.KindBool:
		return &ast.Ident{Name: "bool"}
	case hostbridge.KindInt:
		return &ast.Ident{Name: "int"}
	case hostbridge.KindInt8:
		return &ast.Ident{Name: "int8"}
	case hostbridge.KindInt16:
		return &ast.Ident{Name: "int16"}
	case hostbridge.KindInt32:
		return &ast.Ident{Name: "int32"}
	case hostbridge.KindInt64:
		return &ast.Ident{Name: "int64"}
	case hostbridge.KindUint:
		return &ast.Ident{Name: "uint"}
	case hostbridge.KindUint8:
		return &ast.Ident{Name: "uint8"}
	case hostbridge.KindUint16:
		return &ast.Ident{Name: "uint16"}
	case hostbridge.KindUint32:
		return &ast.Ident{Name: "uint32"}
	case hostbridge.KindUint64:
		return &ast.Ident{Name: "uint64"}
	case hostbridge.KindUintptr:
		return &ast.Ident{Name: "uintptr"}
	case hostbridge.KindFloat32:
		return &ast.Ident{Name: "float32"}
	case hostbridge.KindFloat64:
		return &ast.Ident{Name: "float64"}
	case hostbridge.KindComplex64:
		return &ast.Ident{Name: "complex64"}
	case hostbridge.KindComplex128:
		return &ast.Ident{Name: "complex128"}
	case hostbridge.KindString:
		return &ast.Ident{Name: "string"}
	case hostbridge.KindPointer:
		if e := reflectTypeExpr(rt.Elem()); e != nil {
			return &ast.StarExpr{X: e}
		}
	case hostbridge.KindSlice:
		if e := reflectTypeExpr(rt.Elem()); e != nil {
			return &ast.ArrayType{Elt: e}
		}
	case hostbridge.KindArray:
		if e := reflectTypeExpr(rt.Elem()); e != nil {
			return &ast.ArrayType{Len: &ast.BasicLit{Kind: token.INT, Value: strconv.Itoa(rt.Len())}, Elt: e}
		}
	case hostbridge.KindMap:
		k, e := reflectTypeExpr(rt.Key()), reflectTypeExpr(rt.Elem())
		if k != nil && e != nil {
			return &ast.MapType{Key: k, Value: e}
		}
	case hostbridge.KindChan:
		if e := reflectTypeExpr(rt.Elem()); e != nil {
			var dir ast.ChanDir
			switch rt.ChanDir() {
			case hostbridge.KindRecvDir:
				dir = ast.RECV
			case hostbridge.KindSendDir:
				dir = ast.SEND
			}
			return &ast.ChanType{Dir: dir, Value: e}
		}
	case hostbridge.KindInterface:
		if rt.Name() == "error" {
			return &ast.Ident{Name: "error"}
		}
		if rt.NumMethod() == 0 {
			return &ast.Ident{Name: "any"}
		}
	}
	return nil
}

// typeOfValue returns a typedef describing a runtime value, for call-site
// inference. Composite builtin values get anonymous kinds (a []int arg
// binds T to "some slice" — enough for `var z T` and T(x) conversions).
func (v *VM) typeOfValue(x runtime.Value) *runtime.TypeDef {
	return v.typeOfValueDepth(x, 0)
}

// maxTyperefDepth bounds the ref walk: a cyclic ref (`var a any;
// p := &a; a = p`) bottoms out on the declared typedef the ref
// already carries instead of recursing forever.
const maxTyperefDepth = 256

// refDeclTyp is the declared element typedef a ref carries when one
// is known — the cyclic-ref answer typeOfValueDepth stops on.
func refDeclTyp(x runtime.Value) *runtime.TypeDef {
	switch r := x.(type) {
	case *runtime.Cell:
		return r.DeclaredTyp()
	case *runtime.FieldRef:
		return r.Def
	}
	return nil
}

func (v *VM) typeOfValueDepth(x runtime.Value, depth int) *runtime.TypeDef {
	if n, ok := x.(*runtime.Named); ok && n.Typ != nil && n.Typ.Kind == runtime.KindPointer {
		// a converted pointer, `(*plain)(t)`, points at a plain although the
		// storage keeps the type of t
		et := n.Typ.Elem
		if et == nil {
			et = v.elemTypedef(v.topFrame(), n.Typ)
		}
		if et != nil {
			return &runtime.TypeDef{Kind: runtime.KindPointer, Elem: et}
		}
	}
	if dv, ok := runtime.Deref(x); ok {
		if depth >= maxTyperefDepth {
			return refDeclTyp(x)
		}
		// a pointer argument: T binds to a pointer-ish typedef — the
		// element has no AST on this path, so Anon stays nil and
		// elem-typed operations on it degrade to traps.
		et := v.typeOfValueDepth(dv, depth+1)
		if gv, ok := dv.(*runtime.GoValue); ok && et == nil {
			// a struct as a host call returned it (time.Now())
			if et = refDeclTyp(x); et == nil {
				et = v.hostTypedefOf(hostbridge.TypeOf(gv.V))
			}
		}
		return &runtime.TypeDef{Kind: runtime.KindPointer, Elem: et}
	}
	switch xv := x.(type) {
	case *runtime.FieldRef:
		if ft := hostbridge.HostFieldType(xv); ft != nil {
			return runtime.AnonPtrTypedefOf(v.hostTypedefOf(ft)) // &e.Offset of a host struct
		}
	case int64:
		return v.builtinTypedef("int")
	case float64:
		return v.builtinTypedef("float64")
	case string:
		return v.builtinTypedef("string")
	case bool:
		return v.builtinTypedef("bool")
	case *runtime.Slice:
		if xv.Typ != nil {
			return xv.Typ
		}
		return &runtime.TypeDef{Kind: runtime.KindSlice}
	case *runtime.Map:
		if xv.Typ != nil {
			return xv.Typ
		}
		return &runtime.TypeDef{Kind: runtime.KindMap}
	case *runtime.Chan:
		if xv.Typ != nil {
			return xv.Typ
		}
		return &runtime.TypeDef{Kind: runtime.KindChan}
	case *runtime.Struct:
		return xv.Def
	case *runtime.Named:
		return xv.Typ // a named arg binds T to its declared type
	case *runtime.GoValue:
		// a boxed basic (complex128 is the common one — it has no
		// scalar runtime.Value) reports its builtin type so
		// TypeOf(ElemZero([]complex128)) still resolves the element.
		switch xv.V.(type) {
		case complex64:
			return v.builtinTypedef("complex64")
		case complex128:
			return v.builtinTypedef("complex128")
		}
		return nil
	case *runtime.TypedNil:
		return xv.Typ
	case *runtime.IfaceNil:
		return xv.Typ
	case *runtime.UConst:
		// an untyped-constant argument binds T to its default type —
		// `id(9)` infers T=int like a var bind would materialize it.
		switch xv.V.Kind() {
		case constant.Int:
			if xv.Rune {
				return v.builtinTypedef("rune")
			}
			return v.builtinTypedef("int")
		case constant.Float:
			return v.builtinTypedef("float64")
		case constant.String:
			return v.builtinTypedef("string")
		case constant.Bool:
			return v.builtinTypedef("bool")
		case constant.Complex:
			return v.builtinTypedef("complex128")
		}
	case *runtime.Function, *runtime.Closure, *runtime.BoundMethod, *runtime.BuiltinFunc:
		return v.funcTypedefOf(x)
	}
	// an engine-internal handle carries no case above — synthesize its
	// tag so call-site inference binds T instead of leaving it unbound.
	if td := v.internalTypedef(x); td != nil {
		return td
	}
	return nil
}

func (v *VM) builtinTypedef(name string) *runtime.TypeDef {
	if v.H.Builtin == nil {
		return nil
	}
	if bv, ok := v.H.Builtin(name); ok {
		if td, ok := bv.(*runtime.TypeDef); ok {
			return td
		}
	}
	return nil
}

// checkTArgs verifies an explicit F[...] / T[...] instantiation against
// the declared constraints. Failures trap with a Go-like message. ctx is
// the generic definition's own typedef context (its package, file imports
// and binds), used to resolve named constraints — including
// self-referential ones like `A Adder[A]` (Go 1.26), which check the
// constraint's required methods against the argument's method set.
func (v *VM) checkTArgs(ctx *runtime.TypeDef, tparams []string, cons []ast.Expr, binds map[string]runtime.Value) error {
	if ctx != nil && len(binds) > 0 {
		// constraint elements may mention the other type parameters
		// (`S ~[]E`): spell them with this instantiation's binds.
		c := runtime.CloneUncached(ctx)
		c.TParams = tparams
		c.Binds = make(map[string]runtime.Value, len(ctx.Binds)+len(binds))
		for k, b := range ctx.Binds {
			c.Binds[k] = b
		}
		for k, b := range binds {
			c.Binds[k] = b
		}
		ctx = c
	}
	for i, tp := range tparams {
		if i >= len(cons) {
			break
		}
		td := typedefOf(binds[tp])
		if td == nil || v.satisfiesConstraint(ctx, cons[i], td) {
			continue
		}
		return fmt.Errorf("type argument %s does not satisfy constraint %s", tdName(td), typeExprName(td.Pkg, cons[i]))
	}
	return nil
}

// satisfiesConstraint approximates Go's constraint check. `any` and
// `comparable` pass; an interface literal checks its type elements
// (~T by underlying-type name, unions by any-match) plus its method
// requirements against the argument's method set; a named or
// instantiated-named constraint resolves through the type index and
// checks the same way — this covers self-referential constraints like
// `A Adder[A]` without ever instantiating the constraint type. Anything
// unresolvable is approximated satisfied — the compiler stays total and
// wrong instantiations may still fail later.
func (v *VM) satisfiesConstraint(ctx *runtime.TypeDef, cons ast.Expr, td *runtime.TypeDef) bool {
	switch t := cons.(type) {
	case nil:
		return true
	case *ast.ParenExpr:
		return v.satisfiesConstraint(ctx, t.X, td)
	case *ast.InterfaceType:
		var reqs []string
		for _, m := range t.Methods.List {
			if len(m.Names) > 0 {
				// method requirements — checked against the method set
				for _, n := range m.Names {
					reqs = append(reqs, n.Name)
				}
				continue
			}
			if !v.satisfiesTypeElem(ctx, m.Type, td) {
				return false
			}
		}
		return v.typeHasMethods(td, reqs)
	case *ast.Ident:
		switch t.Name {
		case "any", "comparable":
			return true
		}
		if isBuiltinTypeName(t.Name) {
			return v.satisfiesBasic(ctx, t.Name, td, false)
		}
		// named constraint — resolve it and check its requirements
		if ok, done := v.satisfiesNamed(ctx, t, td); done {
			return ok
		}
		return true
	default:
		// top-level type elements — `T ~int`, `T ~A | ~B`, `T []int`
		// reach the element checker; named/selector/index constraint
		// exprs resolve against the type index first.
		switch cons.(type) {
		case *ast.BinaryExpr, *ast.UnaryExpr, *ast.ArrayType, *ast.MapType, *ast.StarExpr, *ast.ChanType, *ast.FuncType:
			return v.satisfiesTypeElem(ctx, cons, td)
		case *ast.SelectorExpr, *ast.IndexExpr, *ast.IndexListExpr:
			if ok, done := v.satisfiesNamed(ctx, cons, td); done {
				return ok
			}
		}
		return true
	}
}

// satisfiesTypeElem checks one type element inside a constraint interface.
func (v *VM) satisfiesTypeElem(ctx *runtime.TypeDef, e ast.Expr, td *runtime.TypeDef) bool {
	switch t := e.(type) {
	case *ast.BinaryExpr:
		if t.Op == token.OR {
			return v.satisfiesTypeElem(ctx, t.X, td) || v.satisfiesTypeElem(ctx, t.Y, td)
		}
		return true
	case *ast.UnaryExpr:
		if t.Op == token.TILDE {
			// `~int` matches any type whose UNDERLYING type is int —
			// a named `type MyInt int` satisfies it; peel the argument.
			u := v.peelNamed(td)
			if runtime.IsCompositeTypeExpr(t.X) {
				// A fully bound composite decides in the constraint's own
				// declaration context. Only missing information (notably a
				// parameter inferred later, such as E in `S ~[]E`) falls
				// back to the older approximate answers.
				if match, decided := v.compareCompositeTypeElem(ctx, t.X, td, true); decided {
					return match
				}
				if v.satisfiesBasic(ctx, typeExprName(td.Pkg, t.X), u, true) {
					return true
				}
				if ctx != nil && mentionsUnbound(t.X, ctx) {
					return compositeKindMatches(t.X, u)
				}
				return false
			}
			return v.satisfiesBasic(ctx, typeExprName(td.Pkg, t.X), u, true)
		}
		return v.satisfiesTypeElem(ctx, t.X, td)
	case *ast.ParenExpr:
		return v.satisfiesTypeElem(ctx, t.X, td)
	case *ast.InterfaceType:
		// embedded interface literal — check its declared methods
		var reqs []string
		for _, m := range t.Methods.List {
			for _, n := range m.Names {
				reqs = append(reqs, n.Name)
			}
		}
		return v.typeHasMethods(td, reqs)
	case *ast.Ident, *ast.SelectorExpr, *ast.IndexExpr, *ast.IndexListExpr:
		if ok, done := v.satisfiesNamed(ctx, e, td); done {
			return ok
		}
		if id, ok := e.(*ast.Ident); ok {
			switch id.Name {
			case "any":
				return true
			case "comparable":
				// approximated: slices, maps and funcs are never
				// comparable; everything else is let through.
				if u := v.peelNamed(td); u != nil {
					switch u.Kind {
					case runtime.KindSlice, runtime.KindMap, runtime.KindFunc:
						return false
					}
				}
				return true
			case "error":
				return v.typeHasMethods(td, []string{"Error"})
			}
		}
		// bare type element: exact type-name match
		return v.satisfiesBasic(ctx, typeExprName(td.Pkg, e), td, false)
	case *ast.StarExpr, *ast.ArrayType, *ast.MapType, *ast.ChanType, *ast.FuncType:
		// the element is spelled in the constraint's file, whose package
		// names the argument's may not have. A decided mismatch is final —
		// falling through to the lossy name compare would equate same-named
		// types declared in different packages.
		if match, decided := v.compareCompositeTypeElem(ctx, e, td, false); decided {
			return match
		}
		return v.satisfiesBasic(ctx, typeExprName(td.Pkg, e), td, false)
	default:
		return v.satisfiesBasic(ctx, typeExprName(td.Pkg, e), td, false)
	}
}

// compareCompositeTypeElem compares a composite constraint element with td
// in the constraint's declaration context. decided is false when the
// comparison lacks information — an unbound type parameter, a missing
// context, or an argument whose type expression is unavailable — and the
// caller must keep its approximate fallback. A decided false is a definite
// mismatch and must not fall through to lossy name comparison.
func (v *VM) compareCompositeTypeElem(ctx *runtime.TypeDef, e ast.Expr, td *runtime.TypeDef, under bool) (match, decided bool) {
	if ctx == nil || td == nil || mentionsUnbound(e, ctx) {
		return false, false
	}
	el := &runtime.TypeDef{Pkg: ctx.Pkg, File: ctx.File, Binds: ctx.Binds}
	want := runtime.TypSpelling(e, el)
	if !under {
		td = v.peelAlias(td)
		if td == nil {
			return false, false
		}
		// Exact composite terms are unnamed types: a defined type never
		// satisfies one, however close its underlying type is. Aliases peel
		// because they are the type they name.
		if td.Name != "" {
			return false, true
		}
		x := runtime.TypeExpr(td)
		if x == nil {
			return false, false
		}
		return want == runtime.TypSpelling(x, td), true
	}

	u := v.peelNamed(td)
	if u == nil {
		return false, false
	}
	if _, ok := ast.Unparen(e).(*ast.ChanType); ok {
		// the underlying view drops the channel's direction
		x := runtime.TypeExpr(u)
		if x == nil {
			return false, false
		}
		return want == runtime.TypSpelling(x, u), true
	}
	// only the argument's outer layer peels: a named element keeps its
	// declared identity inside `[]E` (TypSpelling, not the underlying view,
	// which would expand it).
	shape := v.underlyingShape(u)
	if shape == "" {
		return false, false
	}
	return want == shape, true
}

// mentionsUnbound reports whether e names one of ctx's type parameters
// that has no bind yet.
func mentionsUnbound(e ast.Expr, ctx *runtime.TypeDef) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok || found {
			return !found
		}
		for _, tp := range ctx.TParams {
			if tp == id.Name {
				if _, bound := ctx.Binds[tp]; !bound {
					found = true
				}
			}
		}
		return true
	})
	return found
}

// compositeKindMatches reports whether td has the kind a composite type
// expression spells (`[]E`, `map[K]V`, `*T`, `chan T`, `func(...)`).
func compositeKindMatches(e ast.Expr, td *runtime.TypeDef) bool {
	if td == nil {
		return false
	}
	switch te := e.(type) {
	case *ast.ArrayType:
		return runtime.IsArrayOrSliceKind(td.Kind) && runtime.ArrayTypedef(td) == (te.Len != nil)
	case *ast.MapType:
		return td.Kind == runtime.KindMap
	case *ast.StarExpr:
		return td.Kind == runtime.KindPointer
	case *ast.ChanType:
		return td.Kind == runtime.KindChan
	case *ast.FuncType:
		return td.Kind == runtime.KindFunc
	}
	return false
}

// satisfiesNamed resolves a named or instantiated constraint element
// (`io.Reader`, `Adder[T]`) through the type index and checks the targ
// against it: an interface checks its required methods, a concrete type
// requires an exact match. done=false means unresolvable — callers fall
// back to their approximation.
// constraintBase returns the named constraint e references — its
// instantiated `C[...]` spelling reduces to the C itself — or nil when
// e is not a named constraint (literal interfaces, builtins).
func constraintBase(e ast.Expr) ast.Expr {
	switch x := e.(type) {
	case *ast.IndexExpr:
		return x.X
	case *ast.IndexListExpr:
		return x.X
	case *ast.Ident:
		if isBuiltinTypeName(x.Name) {
			return nil
		}
		return x
	case *ast.SelectorExpr:
		return x
	}
	return nil
}

// constraintType resolves a named constraint's typedef for keying and
// checking — nil for literals, builtins and the unresolvable.
func (v *VM) constraintType(ctx *runtime.TypeDef, e ast.Expr) *runtime.TypeDef {
	if v.H.ResolveType == nil {
		return nil
	}
	base := constraintBase(e)
	if base == nil {
		return nil
	}
	nt, err := v.H.ResolveType(ctx, base)
	if err != nil {
		return nil
	}
	return nt
}

func (v *VM) satisfiesNamed(ctx *runtime.TypeDef, e ast.Expr, td *runtime.TypeDef) (ok bool, done bool) {
	nt := v.constraintType(ctx, e)
	if nt == nil {
		return false, false
	}
	if nt.Kind == runtime.KindInterface {
		// the constraint's type elements and embedded interfaces
		// constrain the argument too — checking only the method set
		// would let `interface{ ~int }` accept every type.
		for _, e := range nt.IEmbeds {
			if !v.satisfiesTypeElem(nt, e, td) {
				return false, true
			}
		}
		return v.typeHasMethods(td, v.ifaceReqNames(nt)), true
	}
	return v.sameTypeDef(td, nt), true
}

// ifaceReqNames collects a resolved interface typedef's required method
// names through the engine's recursive interface requirement walk.
func (v *VM) ifaceReqNames(nt *runtime.TypeDef) []string {
	if v.H.IfaceReqs != nil {
		if reqs, err := v.H.IfaceReqs(nt); err == nil && reqs != nil {
			out := make([]string, 0, len(reqs))
			for name := range reqs {
				out = append(out, name)
			}
			return out
		}
	}
	return nt.MReqs
}

// typeHasMethods reports whether td's method set covers every required
// name — generic methods are already excluded from method sets (they
// cannot satisfy interfaces). nil td or no method hook passes: an
// unresolvable targ traps later on use anyway.
func (v *VM) typeHasMethods(td *runtime.TypeDef, reqs []string) bool {
	if len(reqs) == 0 || td == nil || v.H.TypeMethods == nil {
		return true
	}
	ms, err := v.H.TypeMethods(td)
	if err != nil || ms == nil {
		return len(reqs) == 0
	}
	for _, r := range reqs {
		if _, ok := ms[r]; !ok {
			return false
		}
	}
	return true
}

// tdNameOrAnon is the exact-type name for bare constraint elements:
// `interface{ int }` matches only `int`, not a defined `type MyInt int`.
func tdNameOrAnon(td *runtime.TypeDef) string {
	if td.Name != "" {
		return td.Name
	}
	if td.Anon != nil {
		return typeExprName(td.Pkg, td.Anon)
	}
	return ""
}

// satisfiesBasic reports whether td is the type that the constraint
// element name spells, by name; with under set (`~name`), whether td, an
// underlying type, is the underlying type of name. byte and rune are the
// types they are aliases of, unless a declaration gives them another
// meaning.
func (v *VM) satisfiesBasic(ctx *runtime.TypeDef, name string, td *runtime.TypeDef, under bool) bool {
	if (name == "byte" || name == "rune") && v.H.ResolveType != nil {
		if nt, err := v.H.ResolveType(ctx, ast.NewIdent(name)); err == nil && nt != nil {
			switch nt = v.peelAlias(nt); {
			case nt == nil:
			case nt.Spec != nil && !under:
				return v.sameTypeDef(td, nt)
			default:
				if u := v.peelNamed(nt); u != nil {
					name = underlyingNameOf(u)
				}
			}
		}
	}
	have := tdNameOrAnon(td)
	if under {
		have = underlyingNameOf(td)
	} else if (have == "byte" || have == "rune") && td.Spec != nil {
		return have == name
	}
	return runtime.CanonicalBasicName(have) == runtime.CanonicalBasicName(name)
}

// underlyingNameOf follows Anon to a builtin-ish shape name for `~T`.
func underlyingNameOf(td *runtime.TypeDef) string {
	if td.Anon != nil {
		return typeExprName(td.Pkg, td.Anon)
	}
	if td.Name != "" {
		return td.Name
	}
	return ""
}

var builtinTypeNames = map[string]bool{
	"bool": true, "string": true,
	"int": true, "int8": true, "int16": true, "int32": true, "int64": true,
	"uint": true, "uint8": true, "uint16": true, "uint32": true, "uint64": true,
	"uintptr": true, "byte": true, "rune": true,
	"float32": true, "float64": true, "complex64": true, "complex128": true,
}

func isBuiltinTypeName(n string) bool { return builtinTypeNames[n] }

// hostArgAs lifts x for a host parameter — the frame-dependent hooks go
// to hostbridge.Lift through ArgAsHooks built per call.
func (v *VM) hostArgAs(fr *frame, x runtime.Value, td *runtime.TypeDef, depth int) runtime.Value {
	return hostbridge.Lift(x, td, &hostbridge.ArgAsHooks{
		PeelNamed: v.peelNamed,
		ElemOf: func(td *runtime.TypeDef) *runtime.TypeDef {
			return v.elemTypedef(nil, td)
		},
		MapKeyOf: func(td *runtime.TypeDef) *runtime.TypeDef {
			return v.mapKeyTypedef(nil, td)
		},
		ArrayLen: func(td *runtime.TypeDef) (int64, bool) {
			return v.arrayLen(fr, td)
		},
		Coerce: func(x runtime.Value, td *runtime.TypeDef) runtime.Value {
			return v.coerce(fr, x, td)
		},
		Trap:       fr.trap,
		TypeNameOf: typeNameOf,
		TdName:     tdName,
	}, depth)
}

// hostArgAsChecked is hostArgAs reporting a mismatch as gc's template
// error, `wrong type for value; expected T; got U`, rather than a trap.
func (v *VM) hostArgAsChecked(x runtime.Value, td *runtime.TypeDef, spell string) (r runtime.Value, err error) {
	defer func() {
		if p := recover(); p != nil {
			if _, ok := p.(*runtime.Trap); !ok {
				panic(p)
			}
			r, err = nil, fmt.Errorf("wrong type for value; expected %s; got %s", spell, typeNameOf(x))
		}
	}()
	arg := x
	if u := v.peelNamed(td); u != nil && u.Kind != runtime.KindPointer && u.Kind != runtime.KindInterface {
		// like the template engine's own indirection: a pointer argument
		// fits a parameter of its pointee type.
		switch x.(type) {
		case *runtime.Cell, *runtime.FieldRef, *runtime.IndexRef, *runtime.DerefRef:
			if dv, ok := runtime.Deref(x); ok {
				arg = dv
			}
		}
	}
	return v.hostArgAs(&frame{fn: &runtime.Function{Name: "<template func>"}, v: v, base: len(v.vals)}, arg, td, 0), nil
}

// genericRecv reports whether decl is a method of a generic type.
func genericRecv(decl *ast.FuncDecl) bool {
	if decl == nil || decl.Recv == nil || len(decl.Recv.List) == 0 {
		return false
	}
	typ := ast.Unparen(decl.Recv.List[0].Type)
	if star, ok := typ.(*ast.StarExpr); ok {
		typ = ast.Unparen(star.X)
	}
	_, one := typ.(*ast.IndexExpr)
	_, many := typ.(*ast.IndexListExpr)
	return one || many
}
