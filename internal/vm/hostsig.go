package vm

import (
	"go/ast"
	"sort"
	"strings"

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

// funcTypeFitsHost compares a source function signature with a host
// reflect func type, including parameter and result type identity and
// variadicness.
func (v *VM) funcTypeFitsHostSeen(from *runtime.TypeDef, sig *ast.FuncType, mt hostbridge.Type, seen hostSigSeen) bool {
	if mt.Kind() != hostbridge.KindFunc {
		return false
	}
	params, results := sigExprs(sig.Params), sigExprs(sig.Results)
	if len(params) != mt.NumIn() || len(results) != mt.NumOut() {
		return false
	}
	varReq := false
	if sig.Params != nil && len(sig.Params.List) > 0 {
		_, varReq = sig.Params.List[len(sig.Params.List)-1].Type.(*ast.Ellipsis)
	}
	if varReq != mt.IsVariadic() {
		return false
	}
	for i, e := range params {
		if !v.sigTypeFitsHostSeen(from, e, mt.In(i), seen) {
			return false
		}
	}
	for i, e := range results {
		if !v.sigTypeFitsHostSeen(from, e, mt.Out(i), seen) {
			return false
		}
	}
	return true
}

// sigExprs flattens a field list to one type expr per position —
// `func(a, b int)` yields int twice, and a variadic `...T` spells its
// element as the slice the reflect signature carries.
func sigExprs(fl *ast.FieldList) []ast.Expr {
	if fl == nil {
		return nil
	}
	var out []ast.Expr
	for _, f := range fl.List {
		t := f.Type
		if el, ok := t.(*ast.Ellipsis); ok {
			t = &ast.ArrayType{Lbrack: el.Pos(), Elt: el.Elt}
		}
		n := len(f.Names)
		if n == 0 {
			n = 1
		}
		for j := 0; j < n; j++ {
			out = append(out, t)
		}
	}
	return out
}

// hostGenericOriginMatch reports whether rt is a host instantiation of
// the generic source typedef td. reflect encodes the arguments in the
// instantiation's Name but exposes no type-argument accessor, so only
// the origin head and package path are compared here; the caller checks
// the encoded arguments and specialized underlying signature.
func hostGenericOriginMatch(rt hostbridge.Type, td *runtime.TypeDef) bool {
	if rt == nil || td == nil || td.Pkg == nil {
		return false
	}
	name := rt.Name()
	i := strings.IndexByte(name, '[')
	return i > 0 && name[:i] == td.Name && rt.PkgPath() == td.Pkg.Path
}

type hostSigPair struct {
	source string
	host   hostbridge.Type
}

type hostSigSeen map[hostSigPair]bool

// hostGenericInstName spells the instantiated reflect Name implied by the
// source instantiation's binds. Only package-free scalars and package-level
// named type arguments are spellable here; anything else reports ok=false
// so the structural compare can decide whether it has enough information.
func (v *VM) hostGenericInstName(rt hostbridge.Type, td *runtime.TypeDef) (string, bool) {
	if rt == nil || td == nil || len(td.OuterArgs) > 0 {
		return "", false
	}
	args, ok := v.hostSimpleTypeArgNames(td)
	if !ok {
		return "", false
	}
	name := rt.Name()
	i := strings.IndexByte(name, '[')
	if i <= 0 {
		return "", false
	}
	return name[:i] + "[" + strings.Join(args, ",") + "]", true
}

func (v *VM) hostSimpleTypeArgNames(td *runtime.TypeDef) ([]string, bool) {
	_, own := runtime.InstArgs(td)
	if len(own) == 0 {
		return nil, false
	}
	args := make([]string, 0, len(own))
	for _, a := range own {
		if !a.Bound {
			return nil, false
		}
		s, ok := v.hostSimpleTypeArgName(a.Value)
		if !ok {
			return nil, false
		}
		args = append(args, s)
	}
	return args, true
}

func (v *VM) hostSimpleTypeArgName(x runtime.Value) (string, bool) {
	td, ok := x.(*runtime.TypeDef)
	if !ok || td == nil || len(td.OuterArgs) > 0 {
		return "", false
	}
	if td.Name == "" {
		// A composite type argument carries its shape as syntax:
		// reflect encodes composite arguments inside an instantiation
		// name, so spell it the same way. Shapes with no exact reflect
		// encoding carry placeholders that never match, keeping the
		// comparison conservative.
		if td.Anon == nil {
			return "", false
		}
		if _, ok := td.Anon.(*ast.InterfaceType); ok {
			// reflect expands embedded interfaces into the flattened
			// method set — spell the flattening rather than the syntax.
			return v.hostReflectIfaceSpelling(td)
		}
		// Treating a placeholder as a name would reject even identical
		// types, so report the argument as unspellable and let the caller
		// fall back to the structural or twin channel.
		if s := v.hostReflectTypeSpelling(td.Anon, td); s != "" && !strings.Contains(s, "\x00") {
			return s, true
		}
		return "", false
	}
	td = v.peelAlias(td)
	var base string
	if td.Pkg == nil {
		base = td.Name
		switch td.Name {
		case "byte":
			base = "uint8"
		case "rune":
			base = "int32"
		case "any":
			base = "interface {}"
		}
	} else {
		path := td.Pkg.Path
		local := td.Name
		if strings.HasPrefix(local, path+".") {
			local = local[len(path)+1:]
		} else {
			// rt.String() spells pkgname.Type[args]: the package split is
			// the head's last dot — a dot inside the instantiation
			// arguments (atomic.Pointer[time.Time]) is not a qualifier.
			head, suffix := local, ""
			if i := strings.IndexByte(head, '['); i >= 0 {
				head, suffix = head[:i], head[i:]
			}
			if i := strings.LastIndexByte(head, '.'); i >= 0 {
				head = head[i+1:]
			}
			local = head + suffix
		}
		// A bound typedef may be published under another import path or
		// name. reflect's instantiation encoding always uses the host
		// type's original package path — so rewrite through the host
		// identity when it names the same type the typedef spells. A
		// disagreeing head means the typedef is a deliberate proxy (the
		// stdlib boxes atomic.Value in an AtomicBox), whose own spelling
		// is the canonical one; rewriting through the box would lose it.
		if ht := hostTypedefIdentity(td); ht != nil && ht.Name() != "" {
			htLocal := ht.Name()
			head := htLocal
			if i := strings.IndexByte(head, '['); i >= 0 {
				head = head[:i]
			}
			localHead := local
			if i := strings.IndexByte(localHead, '['); i >= 0 {
				localHead = localHead[:i]
			}
			if td.HostIdent != nil || head == localHead {
				path = ht.PkgPath()
				local = htLocal
				// A typedef with its own type parameters spells the
				// origin: the instantiation arguments come from its
				// binds. Without type parameters the typedef IS the
				// instantiation, and the reflect-encoded arguments are
				// part of its identity.
				if len(td.TParams) > 0 {
					if i := strings.IndexByte(local, '['); i >= 0 {
						local = local[:i]
					}
				}
			}
		}
		if path == "" || local == "" {
			return "", false
		}
		base = path + "." + local
	}
	if len(td.TParams) == 0 {
		return base, len(td.Binds) == 0
	}
	args, ok := v.hostSimpleTypeArgNames(td)
	if !ok {
		return "", false
	}
	return base + "[" + strings.Join(args, ",") + "]", true
}

func hostTypedefIdentity(td *runtime.TypeDef) hostbridge.Type {
	if td.HostIdent != nil {
		return td.HostIdent
	}
	if td.HostScalar != nil {
		return hostbridge.TypeOf(td.HostScalar)
	}
	if td.HostNew == nil {
		return nil
	}
	ht := runtime.HostType(td)
	if ht.Kind() == hostbridge.KindPointer && ht.Name() == "" && ht.Elem().Name() != "" {
		return ht.Elem()
	}
	return ht
}

// genericFuncTypeArgsVisible reports whether every bound type parameter
// occurs in the underlying function type. An unused parameter changes the
// instantiated type identity without changing that signature, so the
// structural compare alone cannot distinguish its arguments.
func genericFuncTypeArgsVisible(td *runtime.TypeDef, ft *ast.FuncType) bool {
	if td == nil || ft == nil || len(td.OuterArgs) > 0 {
		return false
	}
	for _, p := range td.TParams {
		if _, ok := td.Binds[p]; !ok || !typeExprUsesName(ft, p) {
			return false
		}
	}
	return true
}

func typeExprUsesName(e ast.Expr, name string) bool {
	switch t := ast.Unparen(e).(type) {
	case *ast.Ident:
		return t.Name == name
	case *ast.StarExpr:
		return typeExprUsesName(t.X, name)
	case *ast.ArrayType:
		return typeExprUsesName(t.Elt, name)
	case *ast.MapType:
		return typeExprUsesName(t.Key, name) || typeExprUsesName(t.Value, name)
	case *ast.ChanType:
		return typeExprUsesName(t.Value, name)
	case *ast.Ellipsis:
		return typeExprUsesName(t.Elt, name)
	case *ast.IndexExpr:
		return typeExprUsesName(t.X, name) || typeExprUsesName(t.Index, name)
	case *ast.IndexListExpr:
		if typeExprUsesName(t.X, name) {
			return true
		}
		for _, x := range t.Indices {
			if typeExprUsesName(x, name) {
				return true
			}
		}
	case *ast.FuncType:
		return fieldListUsesName(t.Params, name) || fieldListUsesName(t.Results, name)
	case *ast.StructType:
		return fieldListUsesName(t.Fields, name)
	case *ast.InterfaceType:
		return fieldListUsesName(t.Methods, name)
	}
	return false
}

func fieldListUsesName(fl *ast.FieldList, name string) bool {
	if fl == nil {
		return false
	}
	for _, f := range fl.List {
		if typeExprUsesName(f.Type, name) {
			return true
		}
	}
	return false
}

// hostIfaceReqsCover checks the interface method set, flattening embedded
// interfaces through the resolver when available. Requirement keys carry
// the declaring package for unexported names; reflect spells the plain
// method name on both interface and concrete types.
func (v *VM) hostIfaceReqsCover(td *runtime.TypeDef, rt hostbridge.Type, seen hostSigSeen) bool {
	if exact, decided := v.hostNamedIfaceExact(td, rt); decided {
		return exact
	}
	if rt.Kind() == hostbridge.KindInterface {
		// Two interface types in one signature position are identical
		// only when their method sets agree exactly — presence by name
		// is not enough, the signatures themselves must match.
		return v.hostIfaceExactMethods(td, rt, seen)
	}
	// A concrete host type is never identical to an interface type in
	// a signature — except across a facade boundary, where the bound
	// interface (reflect.Type) is intentionally implemented by the
	// facade's concrete type (*RType). The relaxation stays limited to
	// typedefs the host bound rather than source declared: those carry
	// no Spec, while a source-defined interface only ever matches a
	// host interface of the same name, decided above.
	if td.Spec != nil || td.Name == "" {
		return false
	}
	if v.H.IfaceReqs != nil {
		if reqs, err := v.H.IfaceReqs(td); err == nil && reqs != nil {
			if len(reqs) == 0 {
				return rt.Kind() == hostbridge.KindInterface && rt.NumMethod() == 0
			}
			return hostIfaceHasAll(rt, reqs)
		}
	}
	if len(td.MReqs) == 0 {
		return rt.Kind() == hostbridge.KindInterface && rt.NumMethod() == 0
	}
	for _, name := range td.MReqs {
		if _, ok := rt.MethodByName(name); !ok {
			return false
		}
	}
	return true
}

// ifaceReqName strips the declaring-package qualifier an unexported
// requirement key carries; reflect spells the plain method name.
func ifaceReqName(key string) string {
	if i := strings.LastIndexByte(key, '.'); i >= 0 {
		return key[i+1:]
	}
	return key
}

func hostIfaceHasAll(rt hostbridge.Type, reqs map[string]bool) bool {
	for key := range reqs {
		if _, ok := rt.MethodByName(ifaceReqName(key)); !ok {
			return false
		}
	}
	return true
}

// hostIfaceExactMethods compares an interface typedef against a host
// interface type by exact method-set identity: same count, same names,
// and recursively identical signatures. Unresolvable requirement sets
// fall back to counting and naming, the closest spelling-level
// approximation.
func (v *VM) hostIfaceExactMethods(td *runtime.TypeDef, rt hostbridge.Type, seen hostSigSeen) bool {
	// Counting and naming come from the flattened requirements: the
	// signature table keys unexported methods under both the plain and
	// the package-qualified spelling (a count there doubles them), and
	// embedded requirements without a declared signature carry no
	// entry at all.
	var reqs map[string]bool
	if v.H.IfaceReqs != nil {
		if r, err := v.H.IfaceReqs(td); err == nil && r != nil {
			reqs = r
		}
	}
	if reqs == nil {
		reqs = make(map[string]bool, len(td.MReqs))
		for _, name := range td.MReqs {
			reqs[name] = true
		}
	}
	if len(reqs) != rt.NumMethod() {
		return false
	}
	var sigs map[string]*runtime.Function
	if v.H.IfaceSigs != nil {
		if s, err := v.H.IfaceSigs(td); err == nil {
			sigs = s
		}
	}
	for key := range reqs {
		name := ifaceReqName(key)
		mt, ok := rt.MethodByName(name)
		if !ok {
			return false
		}
		if key != name {
			// an unexported method's identity is its declaring
			// package: `a.m` and `b.m` are different methods even with
			// the same signature. reflect carries the declaring
			// package path on the method.
			if mt.PkgPath != key[:len(key)-len(name)-1] {
				return false
			}
		}
		fn := sigs[key]
		if fn == nil {
			fn = sigs[name]
		}
		if fn == nil {
			// a requirement without a declared signature — embedded
			// from a host-bound interface — compares by name only.
			continue
		}
		sig, pkg, file, binds := runtime.FuncSigOf(fn)
		if sig == nil {
			continue
		}
		from := &runtime.TypeDef{Pkg: pkg, File: file, Binds: binds}
		if !v.funcTypeFitsHostSeen(from, sig, mt.Type, seen) {
			return false
		}
	}
	return true
}

// hostNamedIfaceExact decides whether td is exactly the named host
// interface rt: a named interface is identical only to itself, so a
// method-set cover would conflate two distinct interfaces that happen
// to declare the same methods. decided is false when no identity
// channel exists — rt's twin does not resolve (builtins like error, or
// interfaces of packages the engine never loaded) — and the caller
// falls back to the method-set cover as the approximation.

func (v *VM) hostNamedIfaceExact(td *runtime.TypeDef, rt hostbridge.Type) (exact, decided bool) {
	if rt.Kind() != hostbridge.KindInterface || td == nil {
		return false, false
	}
	if hostbridge.HostTwinOf(rt, td) {
		return true, true
	}
	// Bound, proxied and aliased typedefs can carry the same type under
	// another spelling — their identity flows through the twin channel.
	bound := td.HostNew != nil || td.HostIdent != nil || td.HostScalar != nil
	if !bound {
		rtNamed := rt.Name() != ""
		switch {
		case len(td.TParams) > 0 && len(td.Binds) > 0:
			// An instantiated generic interface is identical only to
			// the same origin instantiated at the same arguments: the
			// method set cannot tell G[int] from G[string] when the
			// methods never mention T.
			if !hostGenericOriginMatch(rt, td) {
				return false, true
			}
			if instName, ok := v.hostGenericInstName(rt, td); ok {
				return rt.Name() == instName, true
			}
		case td.Pkg == nil && td.Name == "any":
			// any is an alias of the empty interface literal: identical
			// to the unnamed empty interface only.
			return rt.Name() == "" && rt.NumMethod() == 0, true
		case td.Name == "":
			// An anonymous interface literal is a structural type: never
			// identical to a named type, no matter how the method sets
			// overlap. Only another anonymous interface compares by
			// method set — decided nowhere here.
			if rtNamed {
				return false, true
			}
			return false, false
		default:
			// A named source type identifies with a host type only when
			// the declaring package path and the type name agree, so a
			// mismatch decides here: resolving rt's twin would install
			// the host package even when the script never imports it.
			// A named type is never identical to an anonymous interface
			// or an instantiation either.
			if !rtNamed || strings.Contains(rt.Name(), "[") {
				return false, true
			}
			var path string
			if td.Pkg != nil {
				path = td.Pkg.Path
			}
			// A typedef name can carry its declaring package in qualified
			// form (`image/color.Color`); the host name is always bare.
			local := td.Name
			if strings.HasPrefix(local, path+".") {
				local = local[len(path)+1:]
			} else if i := strings.LastIndexByte(local, '.'); i >= 0 {
				local = local[i+1:]
			}
			return path == rt.PkgPath() && local == rt.Name(), true
		}
	}
	if rt.Name() == "" {
		return false, false
	}
	if v.H.HostTwin != nil {
		if twin := v.H.HostTwin(rt); twin != nil {
			return v.sameTypedef(twin, td), true
		}
	}
	return false, false
}

// hostReflectSpeller carries the active interface-literal path for one
// reflect spelling. Recursive interface embeddings have no finite flattened
// spelling, so revisiting the literal means the type is unspellable here
// rather than something to unfold forever.
type hostReflectSpeller struct {
	v      *VM
	active map[*ast.InterfaceType]bool
}

func newHostReflectSpeller(v *VM) *hostReflectSpeller {
	return &hostReflectSpeller{v: v, active: map[*ast.InterfaceType]bool{}}
}

// hostReflectTypeSpelling spells a type the way reflect encodes it inside
// an instantiation name, using the engine's interface resolver for embedded
// and unexported interface methods.
func (v *VM) hostReflectTypeSpelling(e ast.Expr, ctx *runtime.TypeDef) string {
	return newHostReflectSpeller(v).typeSpelling(e, ctx)
}

func (s *hostReflectSpeller) typeSpelling(e ast.Expr, ctx *runtime.TypeDef) string {
	return runtime.TypReflectSpellingWithIface(e, ctx, s.ifaceExprSpelling)
}

// ifaceExprSpelling adapts an interface literal nested inside a larger type
// expression to the typedef-shaped spelling channel. The literal borrows the
// declaration context of that outer expression so embedded type references
// resolve through the same imports without loading unrelated ones.
func (s *hostReflectSpeller) ifaceExprSpelling(it *ast.InterfaceType, ctx *runtime.TypeDef) (string, bool) {
	td := &runtime.TypeDef{Anon: it}
	if ctx != nil {
		td.Pkg = ctx.Pkg
		td.File = ctx.File
		td.Binds = ctx.Binds
		td.LocalTypes = ctx.LocalTypes
		td.OuterSpell = ctx.OuterSpell
	}
	if it.Methods != nil {
		runtime.SetInterfaceShape(td, it)
	}
	return s.ifaceSpelling(td)
}

// hostReflectIfaceSpelling spells an anonymous interface type argument
// the way reflect encodes it inside an instantiation name: the flattened
// method set in sorted order, `interface { M() int; N() string }`.
// Unexported methods carry their declaring package path, as reflect's
// instantiation encoding does. It reports unspellable when a method carries
// no declared signature.
func (v *VM) hostReflectIfaceSpelling(td *runtime.TypeDef) (string, bool) {
	return newHostReflectSpeller(v).ifaceSpelling(td)
}

func (s *hostReflectSpeller) ifaceSpelling(td *runtime.TypeDef) (string, bool) {
	if s.v.H.IfaceSigs == nil || s.v.H.IfaceReqs == nil {
		return "", false
	}
	var node *ast.InterfaceType
	if td != nil {
		node, _ = td.Anon.(*ast.InterfaceType)
	}
	if node != nil {
		if s.active[node] {
			return "", false
		}
		s.active[node] = true
		defer delete(s.active, node)
	}
	sigs, err := s.v.H.IfaceSigs(td)
	if err != nil {
		return "", false
	}
	reqs, err := s.v.H.IfaceReqs(td)
	if err != nil {
		return "", false
	}
	if len(reqs) == 0 {
		return "interface {}", true
	}
	keys := make([]string, 0, len(reqs))
	for key := range reqs {
		if sigs[key] == nil && sigs[ifaceReqName(key)] == nil {
			return "", false
		}
		keys = append(keys, key)
	}
	// reflect orders exported interface methods before unexported ones,
	// then by the plain method name; the declaring package qualifier only
	// breaks ties between unexported methods of different packages.
	sort.Slice(keys, func(i, j int) bool {
		in, jn := ifaceReqName(keys[i]), ifaceReqName(keys[j])
		iexp, jexp := ast.IsExported(in), ast.IsExported(jn)
		if iexp != jexp {
			return iexp
		}
		if in != jn {
			return in < jn
		}
		return keys[i] < keys[j]
	})
	methods := make([]string, 0, len(keys))
	for _, key := range keys {
		fn := sigs[key]
		if fn == nil {
			fn = sigs[ifaceReqName(key)]
		}
		sig, pkg, file, binds := runtime.FuncSigOf(fn)
		if sig == nil {
			return "", false
		}
		from := &runtime.TypeDef{Pkg: pkg, File: file, Binds: binds}
		x := s.typeSpelling(sig, from)
		if !strings.HasPrefix(x, "func") || strings.Contains(x, "\x00") {
			return "", false
		}
		methods = append(methods, key+strings.TrimPrefix(x, "func"))
	}
	return "interface { " + strings.Join(methods, "; ") + " }", true
}
