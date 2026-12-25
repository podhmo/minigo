package runtime

import (
	"fmt"
	"go/ast"
	"go/token"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"

	"sync/atomic"

	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/syntax"
)

// ---- typedef identity ----
//
// Type identity is judged in many places — DeepEqual, `==` on interface
// values, conversions, type switches — and historically each site grew
// its own comparison (object identity here, name+package there, field
// lists elsewhere) with subtly different answers. The single entry point
// is TypIdentical / TypIdenticalStrict; each caller picks the strength
// its semantics need and the shared spelling machinery below does the
// work.

// TypeID is the identity key a session's intern table maps to one
// canonical *TypeDef: two typedefs with the same TypeID name the same
// type, and every synthesis path that would mint a fresh descriptor for
// it returns the interned one instead. The key is a canonical string —
// comparable, hashable and readable in diagnostics.
//
// The components (joined with ':' and ';' separators):
//   - a source-declared type keys on ("src", declaring package path,
//     the parse's *syntax.File — the source version — declaration
//     position, resolved type arguments)
//   - a host-bound type keys on ("host", the REPRESENTED type's
//     (PkgPath, Name), type arguments) — never the Go type of the
//     carrier: atomicBox carries both atomic.Value and atomic.Pointer,
//     and timerChanBox/afterFuncTimer both stand for *time.Timer
//   - an anonymous composite keys on ("anon", kind, the canonical
//     element/underlying spelling)
type TypeID string

// TypIdentical reports whether two typedefs denote the same type, as
// type assertions and interface comparisons require. For reflect.DeepEqual
// use [TypIdenticalStrict], which also requires a declared type to be the
// same *TypeDef; for types in signatures use [SigTypEq], which also
// resolves aliases and compares interfaces as method sets. Here declared
// types are equal by name, package and type arguments (a function-local
// type by its declaration), and anonymous types by structure (`[]int`
// never equals `[]string`, and `struct{X int}` never equals
// `struct{X any}`). byte equals uint8, rune int32, and the predeclared
// any equals interface{}.
func TypIdentical(a, b *TypeDef) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil || a.Kind != b.Kind {
		return false
	}
	if a.Name != "" || b.Name != "" {
		if a.Kind == KindInterface {
			// the predeclared `any` IS the empty interface: `any` and
			// `interface{}` are one type, so `*any` assigns to
			// `*interface{}` like gc. A declared `type any ...` keeps
			// its own identity — sigNamedIface treats it as named.
			ea := a.Name == "any" && !sigNamedIface(a)
			eb := b.Name == "any" && !sigNamedIface(b)
			if ea && eb {
				return true
			}
			if ea || eb {
				other := b
				if eb {
					other = a
				}
				return anonEmptyIface(other)
			}
		}
		if a.Local || b.Local {
			// Every func-local `type` declaration has its own
			// identity: same-named locals in different scopes are
			// distinct types, so identity is the declaration site
			// (Spec) plus instantiation binds — never name+package.
			return a.Spec != nil && a.Spec == b.Spec && bindsEq(a.Binds, b.Binds)
		}
		if a.HostNew != nil || b.HostNew != nil {
			// a host typedef's identity is its native type: the bound
			// registration carries a Pkg while a typedef synthesized
			// from reflect.TypeOf (engine-internal handles, generic
			// inference on unregistered host values) does not — they
			// name the same Go type when their boxes' natives match.
			return a.HostNew != nil && b.HostNew != nil && HostType(a) == HostType(b)
		}
		return a.Name != "" && canonBasicName(a.Name) == canonBasicName(b.Name) && pkgPathEq(a.Pkg, b.Pkg) && bindsEq(a.Binds, b.Binds)
	}
	if a.Anon != nil && b.Anon != nil {
		return TypSpelling(a.Anon, a) == TypSpelling(b.Anon, b)
	}
	if a.Kind == KindPointer && a.Elem != nil && b.Elem != nil {
		// anonymous pointer typedefs fabricated from values carry no
		// spelling AST — *T is identical to *U exactly when T ≡ U.
		return TypIdentical(a.Elem, b.Elem)
	}
	return false
}

// pkgPathEq compares two packages by import path: the same package
// reached through different import edges materializes distinct *Package
// handles, but `a.Pkg == b.Pkg` on those would deny identity between
// typedefs of one declared type. Two nil packages count as equal —
// builtins and the local package both carry nil.
func pkgPathEq(a, b *Package) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Path == b.Path
}

// anonEmptyIface reports whether td is an anonymous empty interface:
// no declared name, no requirements and an InterfaceType spelling (or
// none) with no members — the type `any` expands to.
func anonEmptyIface(td *TypeDef) bool {
	if td.Kind != KindInterface || td.Name != "" ||
		len(td.MReqs) != 0 || len(td.IEmbeds) != 0 {
		return false
	}
	if td.Anon == nil {
		return true
	}
	it, ok := td.Anon.(*ast.InterfaceType)
	return ok && (it.Methods == nil || len(it.Methods.List) == 0)
}

// TypIdenticalStrict is the identity reflect.DeepEqual uses, stricter
// than [TypIdentical]: a declared type is identical only to the same
// *TypeDef (predeclared basic types match by name, with byte = uint8 and
// rune = int32), and anonymous types compare by their underlying
// spelling, so `[]int` vs `[3]int` and `struct{X int}` vs
// `struct{Y int}` stay distinct.
func TypIdenticalStrict(a, b *TypeDef) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil || a.Kind != b.Kind {
		return false
	}
	if a.Name != "" || b.Name != "" {
		// predeclared basic typedefs are global identities — a builtin
		// name built at different sites still names the same type, and
		// the aliases fold: byte is uint8, rune is int32. Declared
		// names (a `type T` decl) stay distinct objects.
		if basicTypedefName(a.Name) && basicTypedefName(b.Name) {
			return canonBasicName(a.Name) == canonBasicName(b.Name)
		}
		return false
	}
	return TypUnderlyingSpelling(a) == TypUnderlyingSpelling(b)
}

// basicTypeNames is the predeclared basic-type set — the names the
// builtin environment binds as KindNamedBasic.
var basicTypeNames = map[string]bool{
	"int": true, "int8": true, "int16": true, "int32": true, "int64": true,
	"uint": true, "uint8": true, "uint16": true, "uint32": true, "uint64": true,
	"uintptr": true, "float32": true, "float64": true,
	"complex64": true, "complex128": true,
	"string": true, "bool": true, "byte": true, "rune": true,
}

// basicTypedefName reports whether name is a predeclared basic type —
// the typedefs whose identity is the name itself.
func basicTypedefName(name string) bool {
	return basicTypeNames[name]
}

// basicTypedefs are the shared basic-type typedefs handed to values
// materialized outside name resolution (host-unboxed slice elements) —
// one object per name keeps the a == b fast path and matches the
// builtin environment's typedefs under canonical-name identity. Built
// eagerly so reads are goroutine-safe by construction.
var basicTypedefs = func() map[string]*TypeDef {
	tds := make(map[string]*TypeDef, len(basicTypeNames))
	for name := range basicTypeNames {
		tds[name] = &TypeDef{Name: name, Kind: KindNamedBasic}
	}
	return tds
}()

// BasicTypedef returns the shared typedef of the predeclared basic type
// name ("int", "string", "byte", ...), or nil for other names.
func BasicTypedef(name string) *TypeDef {
	return basicTypedefs[name]
}

// BasicNameOf returns the predeclared basic type td is or is defined
// directly over: `type F32 float32` and float32 itself both give
// "float32". It returns "" for other types.
func BasicNameOf(td *TypeDef) string {
	return TypedefIdentOf(td, basicTypedefName)
}

// canonBasicName folds predeclared aliases: byte is uint8 and rune is
// int32 — an alias spelled at a call site and its canonical name are the
// same type.
func canonBasicName(n string) string { return CanonicalBasicName(n) }

// CanonicalBasicName maps the predeclared aliases to the types they
// stand for — "byte" to "uint8", "rune" to "int32" — and returns any
// other name unchanged.
func CanonicalBasicName(n string) string {
	switch n {
	case "byte":
		return "uint8"
	case "rune":
		return "int32"
	}
	return n
}

// bindsEq compares generic instantiation bindings: `Wrap[int]` and
// `Wrap[string]` share Name+Pkg but instantiate differently — a declared
// type is identical only when its type arguments are.
func bindsEq(a, b map[string]Value) bool {
	return bindsEqBy(a, b, bindArgEq)
}

// bindsEqBy compares instantiation bindings pairwise with eq — the
// callers' element compare (bindArgEq, sigComparer.bindArgEqSig)
// decides whether arguments identify by declaration or by spelling.
func bindsEqBy(a, b map[string]Value, eq func(a, b Value) bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k, av := range a {
		bv, ok := b[k]
		if !ok || !eq(av, bv) {
			return false
		}
	}
	return true
}

func bindArgEq(a, b Value) bool {
	at, aok := a.(*TypeDef)
	bt, bok := b.(*TypeDef)
	if aok != bok {
		return false
	}
	if !aok {
		return a == b
	}
	return TypIdentical(at, bt)
}

// ---- type spelling ----

// TypSpelling renders a type expression to a string that identifies the
// type: anonymous types are identical when their spellings are equal,
// including struct field tags and signatures. ctx is the typedef the expression was written under; its
// type arguments substitute type parameters, and names are qualified by
// package path through its file's imports, so `[]Foo` written in two
// packages differs. A nil ctx leaves names unqualified. For the
// reflect-style display form, use [TypGoSpelling].
func TypSpelling(e ast.Expr, ctx *TypeDef) string {
	return typSpelling(e, ctx, false)
}

// typSpelling spells e like TypSpelling; under=true renders the
// underlying-type view instead, where channel direction is ignored
// (`chan T`, `<-chan T` and `chan<- T` share the underlying chan T).
// pkgAliasTarget resolves a non-generic package-level `type A = T` to
// T's expression and the alias decl's spelling context.
func pkgAliasTarget(pkg *Package, name string) (ast.Expr, *TypeDef) {
	if pkg.Index == nil {
		return nil, nil
	}
	info := ConcreteIndex(pkg.Index).Types[name]
	if info == nil || info.Decl == nil {
		return nil, nil
	}
	ts, ok := info.Decl.Spec.(*ast.TypeSpec)
	if !ok || !ts.Assign.IsValid() || ts.TypeParams != nil {
		return nil, nil
	}
	return ts.Type, &TypeDef{Pkg: pkg, File: info.Decl.File}
}

// ctxPkg returns the package a type-expression's declaring context
// belongs to — nil for spelling without a declaration context.
func ctxPkg(ctx *TypeDef) *Package {
	if ctx == nil {
		return nil
	}
	return ctx.Pkg
}

func typSpelling(e ast.Expr, ctx *TypeDef, under bool) string {
	var binds map[string]Value
	var file *syntax.File
	var pkg *Package
	if ctx != nil {
		binds, file, pkg = ctx.Binds, ctx.File, ctx.Pkg
	}
	switch t := e.(type) {
	case *ast.Ident:
		// a func-local `type` decl shadows everything above the block:
		// an alias spells its target (C is int32, not a pkg-qualified
		// C — two same-named local aliases never collide) and a declared
		// local type is unique to its decl site.
		if ctx != nil && ctx.LocalTypes != nil {
			if ltd := ctx.LocalTypes[t.Name]; ltd != nil {
				return typLocalSpelling(ltd, under)
			}
		}
		if btd := boundTypedef(binds, t.Name); btd != nil {
			return typBoundSpellingU(btd, under)
		}
		// `any` IS interface{} unless a package declaration shadows it —
		// spell the expansion so a func(any) any signature identifies
		// with func(interface{}) interface{}.
		if t.Name == "any" && !pkgDeclaresType(pkg, t.Name) {
			return "interface{}"
		}
		if pkg != nil && pkgDeclaresType(pkg, t.Name) {
			// A package declaration shadows even a predeclared name
			// (`type byte struct{}`). A package-level alias remains
			// transparent; a declared type keeps its package identity.
			if x, actx := pkgAliasTarget(pkg, t.Name); x != nil {
				return typSpelling(x, actx, under)
			}
			return pkg.Path + "." + t.Name
		}
		if predeclaredTypeName(t.Name) {
			return canonBasicName(t.Name)
		}
		if pkg != nil {
			return pkg.Path + "." + t.Name
		}
		return canonBasicName(t.Name)
	case *ast.StarExpr:
		return "*" + typSpelling(t.X, ctx, under)
	case *ast.ArrayType:
		if t.Len != nil {
			return "[" + TypLenName(ArrayLenExpr(ctxPkg(ctx), t)) + "]" + typSpelling(t.Elt, ctx, under)
		}
		return "[]" + typSpelling(t.Elt, ctx, under)
	case *ast.Ellipsis:
		// a variadic param is not a slice: func(...int) and func([]int)
		// are different types. (Array `...` lengths spell through
		// typLenName, never reaching here.)
		return "..." + typSpelling(t.Elt, ctx, under)
	case *ast.MapType:
		return "map[" + typSpelling(t.Key, ctx, under) + "]" + typSpelling(t.Value, ctx, under)
	case *ast.ChanType:
		// direction is part of the type identity but not of the
		// underlying type: <-chan T, chan<- T and chan T are three
		// different types sharing the underlying chan T.
		if !under {
			switch t.Dir {
			case ast.RECV:
				return "<-chan " + typSpelling(t.Value, ctx, under)
			case ast.SEND:
				return "chan<- " + typSpelling(t.Value, ctx, under)
			}
		}
		return "chan " + typSpelling(t.Value, ctx, under)
	case *ast.ParenExpr:
		return typSpelling(t.X, ctx, under)
	case *ast.SelectorExpr:
		if id, ok := t.X.(*ast.Ident); ok {
			if p := typImportPath(pkg, file, id.Name); p != "" {
				return p + "." + t.Sel.Name
			}
			// an unresolved selector qualifier is a package reference,
			// not a local type name — spell it literally. Type-name
			// spelling would prefix the enclosing package's path and
			// double-qualify synthesized exprs ("bytes.Buffer" coming
			// out "bytes.bytes.Buffer").
			return id.Name + "." + t.Sel.Name
		}
		return typSpelling(t.X, ctx, under) + "." + t.Sel.Name
	case *ast.IndexExpr:
		return typSpelling(t.X, ctx, under) + "[" + typSpelling(t.Index, ctx, under) + "]"
	case *ast.IndexListExpr:
		s := typSpelling(t.X, ctx, under) + "["
		for i, x := range t.Indices {
			if i > 0 {
				s += ","
			}
			s += typSpelling(x, ctx, under)
		}
		return s + "]"
	case *ast.InterfaceType:
		// methods decide identity, so spell them — an empty interface
		// still renders "interface{}".
		if t.Methods == nil || len(t.Methods.List) == 0 {
			return "interface{}"
		}
		var sb strings.Builder
		sb.WriteString("interface{")
		for _, m := range t.Methods.List {
			for _, n := range m.Names {
				sb.WriteString(n.Name)
			}
			sb.WriteString(typSpelling(m.Type, ctx, under))
			sb.WriteString(";")
		}
		sb.WriteString("}")
		return sb.String()
	case *ast.StructType:
		// field names, types and tags all decide identity — an empty
		// struct still renders "struct{}". An embedded field's name is
		// its unqualified type name (`struct{Int}` and `struct{int}` are
		// different types even though Int is an int alias), so embeds
		// spell `derivedName type` like declared fields.
		var sb strings.Builder
		sb.WriteString("struct{")
		if t.Fields != nil {
			for _, f := range t.Fields.List {
				for i, n := range f.Names {
					if i > 0 {
						sb.WriteString(",")
					}
					sb.WriteString(n.Name)
				}
				if len(f.Names) == 0 {
					// `struct{ T }` is not `struct{ T T }`.
					sb.WriteString("embed " + AnonFieldName(f.Type))
				}
				sb.WriteString(" ")
				sb.WriteString(typSpelling(f.Type, ctx, under))
				if tag := structTagKey(f.Tag); tag != "" {
					sb.WriteString(" ")
					sb.WriteString(tag)
				}
				sb.WriteString(";")
			}
		}
		sb.WriteString("}")
		return sb.String()
	case *ast.FuncType:
		var sb strings.Builder
		sb.WriteString("func(")
		sb.WriteString(typFieldSpellings(t.Params, ctx, under))
		sb.WriteString(")")
		if res := typFieldSpellings(t.Results, ctx, under); res != "" {
			sb.WriteString("(")
			sb.WriteString(res)
			sb.WriteString(")")
		}
		return sb.String()
	}
	return fmt.Sprintf("%T", e)
}

// typLocalSpelling spells a func-local typedef for identity. A local
// alias names its target type — `type C = int32` written in two
// scopes differs only in its target — while a declared local type is
// unique to its decl site: two func-local `type D`s never identify, so
// the spec position qualifies the package spelling. Under the
// underlying view both spell their declared body.
func typLocalSpelling(td *TypeDef, under bool) string {
	if td.Anon != nil && (under || td.Kind == KindAlias) {
		return typSpelling(td.Anon, td, under)
	}
	name := td.Name
	if td.Spec != nil {
		name += "@" + strconv.FormatInt(int64(td.Spec.Pos()), 10)
	}
	if td.Pkg != nil {
		return td.Pkg.Path + "." + name
	}
	return name
}

// AnonFieldName returns the field name of an embedded field of type x:
// the unqualified type name, ignoring pointers, packages and type
// arguments.
func AnonFieldName(x ast.Expr) string {
	return syntax.AnonFieldName(x)
}

// structTagKey normalizes a field tag literal for identity spellings:
// an absent tag and an empty tag literal are the same type (Go treats
// a zero-length tag as no tag — $GOROOT/test/fixedbugs/issue15439.go),
// and quote styles fold, so a backquoted tag and a double-quoted one
// spell alike. Returns "" when the field carries no identity-relevant
// tag.
func structTagKey(tag *ast.BasicLit) string {
	if tag == nil {
		return ""
	}
	s, err := strconv.Unquote(tag.Value)
	if err != nil || s == "" {
		return ""
	}
	return strconv.Quote(s)
}

// pkgDeclaresType reports whether the package's own index declares name
// as a type — package-local decls shadow dot imports for a bare ident.
func pkgDeclaresType(pkg *Package, name string) bool {
	if pkg == nil || pkg.Index == nil {
		return false
	}
	d, ok := ConcreteIndex(pkg.Index).Lookup(name)
	return ok && d.Kind == index.TypeDecl
}

// TypReflectSpelling renders e the way reflect encodes a type inside an
// instantiated generic's Name: composite forms follow Type.String, but
// named types qualify by full import path rather than package clause
// name. Shapes source syntax cannot settle exactly — embedded interface
// elements, which reflect expands into the flattened method set, or
// type-parameter references — yield a placeholder that never matches a
// real encoding, so a caller comparing names rejects conservatively.
func TypReflectSpelling(e ast.Expr, ctx *TypeDef) string {
	return typReflectSpelling(e, ctx, nil)
}

// TypReflectSpellingWithIface is [TypReflectSpelling] with a resolver-backed
// spelling channel for interface literals. reflect flattens embedded
// interfaces and qualifies unexported methods by their declaring package;
// source syntax alone carries neither answer.
func TypReflectSpellingWithIface(e ast.Expr, ctx *TypeDef, ifaceSpell func(*ast.InterfaceType, *TypeDef) (string, bool)) string {
	return typReflectSpelling(e, ctx, ifaceSpell)
}

func typReflectSpelling(e ast.Expr, ctx *TypeDef, ifaceSpell func(*ast.InterfaceType, *TypeDef) (string, bool)) string {
	if ifaceSpell == nil && ctx != nil {
		ifaceSpell = ctx.reflectIfaceSpell
	}
	rc := &TypeDef{reflectMode: true, reflectIfaceSpell: ifaceSpell}
	if ctx != nil {
		// a shallow spelling-context clone: TypeDef carries atomics a
		// struct copy must not duplicate, and only these fields feed
		// the spelling walk.
		rc = &TypeDef{
			Pkg: ctx.Pkg, File: ctx.File, Binds: ctx.Binds,
			LocalTypes: ctx.LocalTypes, OuterSpell: ctx.OuterSpell,
			inInstArgs: ctx.inInstArgs, reflectMode: true,
			reflectIfaceSpell: ifaceSpell,
		}
	}
	return TypGoSpelling(e, rc)
}

// reflectBoundTdSpelling spells a concrete typedef bound to a type
// parameter the way reflect encodes it inside an instantiation name.
// It is the typedef-level counterpart of [TypReflectSpelling] for
// positions source syntax cannot reach; shapes without an exact
// channel yield a never-matching placeholder.
func reflectBoundTdSpelling(td *TypeDef, ifaceSpell func(*ast.InterfaceType, *TypeDef) (string, bool)) string {
	if td == nil {
		return "\x00bound"
	}
	if td.Name == "" {
		if td.Anon != nil {
			return TypReflectSpellingWithIface(td.Anon, td, ifaceSpell)
		}
		return "\x00bound"
	}
	if td.Pkg == nil {
		if td.Name == "any" {
			return "interface {}"
		}
		return canonBasicName(td.Name)
	}
	name := td.Name
	path := td.Pkg.Path
	if path != "" {
		name = strings.TrimPrefix(name, path+".")
	}
	if td.Pkg.Name != "" {
		name = strings.TrimPrefix(name, td.Pkg.Name+".")
	}
	if path == "" || name == "" {
		return "\x00bound"
	}
	base := path + "." + name
	if len(td.TParams) == 0 {
		return base
	}
	_, own := InstArgs(td)
	if len(own) == 0 {
		return "\x00bound"
	}
	args := make([]string, 0, len(own))
	for _, a := range own {
		atd, ok := a.Value.(*TypeDef)
		if !a.Bound || !ok {
			return "\x00bound"
		}
		args = append(args, reflectBoundTdSpelling(atd, ifaceSpell))
	}
	return base + "[" + strings.Join(args, ",") + "]"
}

// TypGoSpelling renders the type expression e as Go's reflect.Type.String
// does — `func(int) int`, `interface { M(int) string }`,
// `struct { x int "tag" }` — resolving names in the context of ctx as
// [TypSpelling] does. Use it for display; use TypSpelling for identity.
func TypGoSpelling(e ast.Expr, ctx *TypeDef) string {
	var binds map[string]Value
	var file *syntax.File
	var pkg *Package
	if ctx != nil {
		binds, file, pkg = ctx.Binds, ctx.File, ctx.Pkg
	}
	switch t := e.(type) {
	case *ast.Ident:
		btd := boundTypedef(binds, t.Name)
		if btd == nil && ctx != nil {
			btd = ctx.LocalTypes[t.Name]
		}
		if btd != nil && ctx != nil && len(ctx.OuterSpell) > 0 && btd.Local && len(btd.OuterArgs) == 0 {
			// a function-local decl referenced inside an instantiated
			// generic function spells with the enclosing args —
			// `main.L0[int]` — display only; identity lives on the
			// runtime-declared clone.
			bc := CloneUncached(btd)
			bc.OuterArgs = ctx.OuterSpell
			btd = bc
		}
		if btd != nil {
			if ctx != nil && ctx.reflectMode {
				// a bound argument is a type-parameter reference: the
				// instantiation's answer is the concrete typedef it
				// binds, spelled like any other argument.
				return reflectBoundTdSpelling(btd, ctx.reflectIfaceSpell)
			}
			// display, not identity: a bound argument qualifies by the
			// package's clause name like every other Type.String path —
			// typBoundSpellingU's Pkg.Path qualifier is for identity
			// spelling (<dir>/x.Point would leak the synthetic path).
			s := DisplayName(btd)
			if ctx != nil && ctx.inInstArgs && btd.Gen > 0 {
				s += "\u00b7" + strconv.Itoa(btd.Gen)
			}
			return s
		}
		// Go's Type.String expands the any alias unless a package
		// declaration shadows it — func(any) any displays as
		// func(interface {}) interface {}.
		if t.Name == "any" && !pkgDeclaresType(pkg, t.Name) {
			return "interface {}"
		}
		if pkg != nil && pkgDeclaresType(pkg, t.Name) {
			// Type.String follows a package-level alias to its target;
			// only a declared type keeps its own name below.
			if x, actx := pkgAliasTarget(pkg, t.Name); x != nil {
				// the chase rebuilds the context — a reflect encoding
				// in progress must survive it.
				if ctx != nil && ctx.reflectMode {
					return typReflectSpelling(x, actx, ctx.reflectIfaceSpell)
				}
				return TypGoSpelling(x, actx)
			}
		}
		if predeclaredTypeName(t.Name) && !pkgDeclaresType(pkg, t.Name) {
			return canonBasicName(t.Name)
		}
		if pkg != nil && file != nil && !pkgDeclaresType(pkg, t.Name) {
			// a bare ident in type position may name a dot-imported
			// type — qualify it by the real home's clause name, not
			// this package's (`import . "strings"` spells
			// `strings.Builder`, not `embedpkg.Builder`). Package-local
			// decls shadow dot imports, so they keep the pkg qualifier.
			for _, ref := range pkg.Imports[file] {
				if ref.Alias != "." {
					continue
				}
				ip, err := MaterializeImport(ref)
				if err != nil || ip == nil {
					continue
				}
				// bound packages carry no AST index — their types are
				// TypeDef globals instead.
				qual := ip.Name
				if ctx != nil && ctx.reflectMode {
					qual = ip.Path
				}
				if ipx := ConcreteIndex(ip.Index); ipx != nil {
					if d, ok := ipx.Lookup(t.Name); ok && d.Kind == index.TypeDecl {
						return qual + "." + t.Name
					}
				} else if ip.Globals != nil {
					if v, ok := ip.Globals.Get(t.Name); ok {
						if _, isTD := v.(*TypeDef); isTD {
							return qual + "." + t.Name
						}
					}
				}
			}
		}
		if pkg != nil {
			// Go's Type.String qualifies by package NAME — the main
			// package of `module uc1` spells `main.Box`, not `uc1.Box`.
			// Synthesized composites carry the elem's identity name —
			// "pkg/path.T" — so a path-qualified ident loses its own
			// package prefix before requalifying by name.
			name := t.Name
			if pkg.Path != "" {
				name = strings.TrimPrefix(name, pkg.Path+".")
			}
			// host-bound packages carry no import path — their typedef
			// names are already name-qualified ("bytes.Buffer"), so a
			// requalifying wrapper strips the name prefix too, or it
			// would double ("bytes.bytes.Buffer").
			if pkg.Name != "" {
				name = strings.TrimPrefix(name, pkg.Name+".")
			}
			if ctx != nil && ctx.reflectMode && pkg.Path != "" {
				return pkg.Path + "." + name
			}
			return pkg.Name + "." + name
		}
		return canonBasicName(t.Name)
	case *ast.StarExpr:
		return "*" + TypGoSpelling(t.X, ctx)
	case *ast.ArrayType:
		if t.Len != nil {
			return "[" + TypLenName(ArrayLenExpr(ctxPkg(ctx), t)) + "]" + TypGoSpelling(t.Elt, ctx)
		}
		return "[]" + TypGoSpelling(t.Elt, ctx)
	case *ast.Ellipsis:
		return "..." + TypGoSpelling(t.Elt, ctx)
	case *ast.MapType:
		return "map[" + TypGoSpelling(t.Key, ctx) + "]" + TypGoSpelling(t.Value, ctx)
	case *ast.ChanType:
		switch t.Dir {
		case ast.RECV:
			return "<-chan " + TypGoSpelling(t.Value, ctx)
		case ast.SEND:
			return "chan<- " + TypGoSpelling(t.Value, ctx)
		}
		return "chan " + TypGoSpelling(t.Value, ctx)
	case *ast.ParenExpr:
		return TypGoSpelling(t.X, ctx)
	case *ast.SelectorExpr:
		if id, ok := t.X.(*ast.Ident); ok {
			if p := typImportPath(pkg, file, id.Name); p != "" {
				// a package-level alias expands to its target — neither
				// Type.String nor reflect's encoding ever see the alias
				// name.
				if file != nil && pkg != nil {
					for _, ref := range pkg.Imports[file] {
						// typImportPath already resolved the qualifier to
						// this path; probing names of the file's other
						// imports would do metadata work they never needed.
						if ref.Path != p || ref.Alias == "." || ref.Alias == "_" {
							continue
						}
						local := ref.Alias
						if local == "" {
							local = ImportPackageName(ref)
						}
						if local != id.Name {
							continue
						}
						ip, err := MaterializeImport(ref)
						if err != nil || ip == nil {
							continue
						}
						if x, actx := pkgAliasTarget(ip, t.Sel.Name); x != nil {
							if ctx != nil && ctx.reflectMode {
								return typReflectSpelling(x, actx, ctx.reflectIfaceSpell)
							}
							return TypGoSpelling(x, actx)
						}
					}
				}
				if ctx != nil && ctx.reflectMode {
					// reflect's instantiation encoding qualifies every
					// named type by full import path.
					return p + "." + t.Sel.Name
				}
				// Go qualifies by the imported package's clause name —
				// `net/http.Client` spells `http.Client`, and an
				// `import o "x/odd"` whose package declares `package
				// weird` spells `weird.T`, not the alias or the path
				// basename.
				if name := importClauseName(pkg, file, id.Name); name != "" {
					return name + "." + t.Sel.Name
				}
				return p[strings.LastIndex(p, "/")+1:] + "." + t.Sel.Name
			}
			// exprOf renders a named typedef's identity name as
			// `pkg/path . T`; display requalifies the path by the
			// declaring package's clause name, and imports by their
			// local alias.
			if pkg != nil && id.Name == pkg.Path {
				return pkg.Name + "." + t.Sel.Name
			}
			if file != nil {
				for _, im := range file.Imports {
					if im.Path == id.Name {
						alias := im.Alias
						if alias == "" || alias == "_" || alias == "." {
							alias = im.Path[strings.LastIndex(im.Path, "/")+1:]
						}
						return alias + "." + t.Sel.Name
					}
				}
			}
			// an unresolved ident qualifier is a package reference, not
			// a typename — requalifying it through the ident arm would
			// double the prefix (`bytes.bytes.Buffer` for bound pkgs).
			return id.Name + "." + t.Sel.Name
		}
		return TypGoSpelling(t.X, ctx) + "." + t.Sel.Name
	case *ast.IndexExpr:
		return instHead(t.X, ctx) + "[" + outerSpellPrefix(t.X, ctx) + instArgGoSpelling(t.Index, ctx) + "]" + instArgSuffix(t.X, ctx)
	case *ast.IndexListExpr:
		s := instHead(t.X, ctx) + "[" + outerSpellPrefix(t.X, ctx)
		for i, x := range t.Indices {
			if i > 0 {
				s += ","
			}
			s += instArgGoSpelling(x, ctx)
		}
		return s + "]" + instArgSuffix(t.X, ctx)
	case *ast.InterfaceType:
		if t.Methods == nil || len(t.Methods.List) == 0 {
			return "interface {}"
		}
		if ctx != nil && ctx.reflectMode && ctx.reflectIfaceSpell != nil {
			if s, ok := ctx.reflectIfaceSpell(t, ctx); ok {
				return s
			}
			return "\x00embedded"
		}
		type methodSpelling struct{ key, spelled string }
		var entries []methodSpelling
		for _, m := range t.Methods.List {
			if len(m.Names) == 0 {
				if ctx != nil && ctx.reflectMode {
					// reflect flattens embedded interfaces into the
					// method set; the source element is not the answer.
					return "\x00embedded"
				}
				// embedded interface — the type itself stands in
				em := TypGoSpelling(m.Type, ctx)
				entries = append(entries, methodSpelling{em, em})
				continue
			}
			for _, n := range m.Names {
				if ft, ok := m.Type.(*ast.FuncType); ok {
					entries = append(entries, methodSpelling{n.Name, n.Name + goFuncSig(ft, ctx)})
				}
			}
		}
		// reflect spells an interface's methods in name order, however
		// the source declared them.
		sort.SliceStable(entries, func(i, j int) bool { return entries[i].key < entries[j].key })
		ms := make([]string, 0, len(entries))
		for _, e := range entries {
			ms = append(ms, e.spelled)
		}
		return "interface { " + strings.Join(ms, "; ") + " }"
	case *ast.StructType:
		if t.Fields == nil || len(t.Fields.List) == 0 {
			return "struct {}"
		}
		var fs []string
		for _, f := range t.Fields.List {
			typ := TypGoSpelling(f.Type, ctx)
			if f.Tag != nil {
				tag := f.Tag.Value
				if len(tag) >= 2 && tag[0] == '`' {
					tag = tag[1 : len(tag)-1]
				}
				typ += " " + strconv.Quote(tag)
			}
			if len(f.Names) == 0 {
				fs = append(fs, typ)
				continue
			}
			for _, n := range f.Names {
				fs = append(fs, n.Name+" "+typ)
			}
		}
		return "struct { " + strings.Join(fs, "; ") + " }"
	case *ast.FuncType:
		return "func" + goFuncSig(t, ctx)
	}
	return fmt.Sprintf("%T", e)
}

// FuncSigOf returns the declared signature of a function value, together
// with the package, file and type arguments its names resolve in. A
// method expression (T.M, a bare [*Function] for a method) has the
// receiver as its first parameter; a [BoundMethod] does not. All results
// are nil for values without a declared signature, such as builtins and
// non-functions.
func FuncSigOf(v Value) (*ast.FuncType, *Package, *syntax.File, map[string]Value) {
	switch x := v.(type) {
	case *Function:
		if sig := declFuncSig(x); sig != nil {
			return sig, x.Pkg, x.File, x.Binds
		}
	case *Closure:
		if sig := declFuncSig(x.Fn); sig != nil {
			return sig, x.Fn.Pkg, x.Fn.File, x.Fn.Binds
		}
	case *BoundMethod:
		if x.Fn != nil && x.Fn.Decl != nil && x.Fn.Decl.Type != nil {
			return x.Fn.Decl.Type, x.Fn.Pkg, x.Fn.File, x.Fn.Binds
		}
	}
	return nil, nil, nil, nil
}

// declFuncSig returns the signature a declared function carries as a
// value: a method declaration signs with the receiver prepended (a bare
// Function value only surfaces as a method expression — BoundMethod
// takes the receiver-less path in FuncSigOf).
func declFuncSig(fn *Function) *ast.FuncType {
	if fn == nil || fn.Decl == nil || fn.Decl.Type == nil {
		return nil
	}
	if fn.Decl.Recv == nil || len(fn.Decl.Recv.List) == 0 {
		return fn.Decl.Type
	}
	params := []*ast.Field{fn.Decl.Recv.List[0]}
	if fn.Decl.Type.Params != nil {
		params = append(params, fn.Decl.Type.Params.List...)
	}
	return &ast.FuncType{Params: &ast.FieldList{List: params}, Results: fn.Decl.Type.Results}
}

// FuncGoSpelling renders the type of a script function value as Go's
// reflect.Type.String does — `func(int) int`, `func() error` — with type
// parameters replaced by their arguments. ok is false when [FuncSigOf]
// finds no declared signature.
func FuncGoSpelling(v Value) (string, bool) {
	sig, pkg, file, binds := FuncSigOf(v)
	if sig == nil {
		return "", false
	}
	return TypGoSpelling(sig, &TypeDef{Pkg: pkg, File: file, Binds: binds}), true
}

// TypeResolver supplies the engine lookups [SigTypEq] and [SigIdentical]
// need: alias targets, interface method sets, resolution of a type
// expression where it was declared, and element types. A nil
// TypeResolver is allowed; the comparison then falls back to comparing
// spellings, which can only report fewer types as identical.
type TypeResolver interface {
	// PeelAlias follows `type A = B` chains to the aliased target;
	// resolvers without alias support return td unchanged.
	PeelAlias(td *TypeDef) *TypeDef
	// IfaceReqs and IfaceSigs expand an interface typedef's flattened
	// requirement set — names, and the signature-carrying members.
	// An error reports "unavailable", folding the compare back to
	// identity spelling.
	IfaceReqs(td *TypeDef) (map[string]bool, error)
	IfaceSigs(td *TypeDef) (map[string]*Function, error)
	// ResolveType resolves a signature expr in `from`'s declaring
	// context; (nil, nil) means "unresolvable", falling the compare
	// back to spelling.
	ResolveType(from *TypeDef, x ast.Expr) (*TypeDef, error)
	// ElemOf resolves the element typedef of a container carrying no
	// AST; (nil, nil) means "unresolvable".
	ElemOf(td *TypeDef) (*TypeDef, error)
	// Underlying follows declared chains (`type C B`, alias links) to
	// the shape-giving typedef; resolvers without it return td.
	Underlying(td *TypeDef) *TypeDef
}

// SigTypEq reports whether two typedefs appearing in signatures denote
// the same type. It extends [TypIdentical] with what spellings cannot
// show: an alias equals its target (`type A = int` is int), anonymous
// interfaces compare as method sets (member order, embedding, and the
// any/interface{} spelling do not matter), and composite types compare
// element by element. Whatever res cannot resolve is compared by
// spelling, and an interface method whose signature only one side knows
// makes the two differ.
func SigTypEq(a, b *TypeDef, res TypeResolver) bool {
	return sigComparer{res: orResolver(res), strict: true}.sigTypEq(a, b)
}

// SigIdentical reports whether method dyn satisfies the interface method
// req: their declared signatures must be identical under [SigTypEq]. A
// method without a declared signature satisfies by name alone. [SigMemo] caches the results.
func SigIdentical(req, dyn *Function, res TypeResolver) bool {
	return sigComparer{res: orResolver(res)}.sigIdentical(req, dyn)
}

// SigMemo caches [SigIdentical] results per pair of *Function values.
// A result depends only on the two Functions (their decl, package, file
// and binds) and the resolver, so share one memo only among callers whose
// TypeResolver gives the same answers, such as the interpreters of one
// engine. A Function copied with new binds is a new key. The zero value is ready to use and safe for concurrent use.
type SigMemo struct {
	// Interface satisfaction compares the same pairs over and over —
	// every conversion of a *ast.Ident to ast.Expr re-checks End(),
	// Pos() and exprNode() — and each fresh compare allocates typedef
	// shells and walks both signatures.
	m sync.Map
}

type sigMemoKey struct{ req, dyn *Function }

// Identical is [SigIdentical] through the memo. A nil memo compares
// without remembering.
func (s *SigMemo) Identical(req, dyn *Function, res TypeResolver) bool {
	if s == nil || req == nil || dyn == nil {
		return SigIdentical(req, dyn, res)
	}
	k := sigMemoKey{req, dyn}
	if ok, hit := s.m.Load(k); hit {
		return ok.(bool)
	}
	ok := SigIdentical(req, dyn, res)
	s.m.Store(k, ok)
	return ok
}

// sigComparer carries the resolver the semantic signature comparator
// consults, keeping the compare's method shape. strict asks for type
// identity: an interface method whose signature is unknown on one side only
// (a bound io.Reader's Read against a declared one) is a mismatch, where
// method satisfaction accepts it by name.
type sigComparer struct {
	res    TypeResolver
	strict bool
}

// noResolver answers "unavailable" for every lookup — the comparator's
// spellings-only baseline.
type noResolver struct{}

func (noResolver) PeelAlias(td *TypeDef) *TypeDef                   { return td }
func (noResolver) IfaceReqs(*TypeDef) (map[string]bool, error)      { return nil, errNoResolver }
func (noResolver) IfaceSigs(*TypeDef) (map[string]*Function, error) { return nil, errNoResolver }
func (noResolver) ResolveType(*TypeDef, ast.Expr) (*TypeDef, error) { return nil, nil }
func (noResolver) ElemOf(*TypeDef) (*TypeDef, error)                { return nil, nil }
func (noResolver) Underlying(td *TypeDef) *TypeDef                  { return td }

var errNoResolver = fmt.Errorf("no type resolver")

// methodSetEpoch counts in-place edits of a built typedef's method set
// (a REPL graft onto a live typedef). Caches of interface satisfaction
// keyed by typedef identity stay valid only within one epoch.
var methodSetEpoch atomic.Uint64

// MethodSetEpoch reports a counter that [MethodSetsChanged] increments.
// Caches of interface-satisfaction results are valid only while it is
// unchanged.
func MethodSetEpoch() uint64 { return methodSetEpoch.Load() }

// MethodSetsChanged must be called after mutating [TypeDef.Methods] of a
// typedef that may already have been checked against an interface; see
// [MethodSetEpoch].
func MethodSetsChanged() { methodSetEpoch.Add(1) }

func orResolver(res TypeResolver) TypeResolver {
	if res == nil {
		return noResolver{}
	}
	return res
}

// sigIdentical compares two members' declared signatures — an interface
// requirement and the concrete method offered against it. Either side
// lacking a decl signature (synthesized shims) satisfies by name.
func (c sigComparer) sigIdentical(req, dyn *Function) bool {
	if req == nil || dyn == nil || req.Decl == nil || dyn.Decl == nil || req.Decl.Type == nil || dyn.Decl.Type == nil {
		return true
	}
	rt := &TypeDef{Kind: KindFunc, Anon: req.Decl.Type, Pkg: req.Pkg, File: req.File, Binds: req.Binds}
	dt := &TypeDef{Kind: KindFunc, Anon: dyn.Decl.Type, Pkg: dyn.Pkg, File: dyn.File, Binds: dyn.Binds}
	return c.sigTypEq(rt, dt)
}

// sigTypEq reports whether two typedefs name the same type where a
// signature spells them — TypIdentical's judgment plus the
// normalizations a spelling cannot see: an alias resolves to its
// target (`type A = int` IS int), anonymous interfaces compare as
// method SETS (member order and the any/interface{} spelling never
// decide identity, and embedded requirements flatten into the set),
// and composite elements — slice and array elems, map keys and
// values, chan elems, pointer pointees, struct fields, func params
// and results, instantiation args — compare recursively so
// normalization reaches any depth. Named declared types keep
// TypIdentical's decl-site identity; anything unresolvable falls back
// to the identity spelling, so the judgment never gets weaker than
// the spelling compare it replaces.
func (c sigComparer) sigTypEq(a, b *TypeDef) bool {
	a = c.res.PeelAlias(a)
	b = c.res.PeelAlias(b)
	if a == b {
		return true
	}
	if a == nil || b == nil || a.Kind != b.Kind {
		return false
	}
	if a.Kind == KindInterface {
		return c.ifaceTypEq(a, b)
	}
	if a.Name != "" || b.Name != "" {
		return c.namedTypEq(a, b)
	}
	aa, bb := sigAnonOf(a), sigAnonOf(b)
	if aa == nil || bb == nil {
		return TypIdentical(a, b)
	}
	switch a.Kind {
	case KindFunc:
		fa, oka := aa.(*ast.FuncType)
		fb, okb := bb.(*ast.FuncType)
		if !oka || !okb {
			return TypIdentical(a, b)
		}
		return c.sigFieldListEq(fa.Params, a, fb.Params, b) &&
			c.sigFieldListEq(fa.Results, a, fb.Results, b)
	case KindSlice:
		at, oka := aa.(*ast.ArrayType)
		bt, okb := bb.(*ast.ArrayType)
		if !oka || !okb {
			// an element-carrying typedef has no length — it never
			// identifies with an array.
			if ar, ok := aa.(*ast.ArrayType); ok && ar.Len != nil {
				return false
			}
			if ar, ok := bb.(*ast.ArrayType); ok && ar.Len != nil {
				return false
			}
			return c.sigElemEq(a, b)
		}
		if (at.Len == nil) != (bt.Len == nil) {
			return false // []T and [N]T are different types
		}
		if at.Len != nil && !sigLenEq(ArrayLenExpr(a.Pkg, at), ArrayLenExpr(b.Pkg, bt)) {
			return false
		}
		return c.sigExprEq(at.Elt, a, bt.Elt, b)
	case KindMap:
		am, oka := aa.(*ast.MapType)
		bm, okb := bb.(*ast.MapType)
		if !oka || !okb {
			return TypIdentical(a, b)
		}
		return c.sigExprEq(am.Key, a, bm.Key, b) && c.sigExprEq(am.Value, a, bm.Value, b)
	case KindChan:
		ac, oka := aa.(*ast.ChanType)
		bc, okb := bb.(*ast.ChanType)
		if !oka || !okb {
			return c.sigElemEq(a, b)
		}
		// direction is part of chan identity — <-chan T, chan<- T and
		// chan T are three different types.
		return ac.Dir == bc.Dir && c.sigExprEq(ac.Value, a, bc.Value, b)
	case KindPointer:
		ap, oka := aa.(*ast.StarExpr)
		bp, okb := bb.(*ast.StarExpr)
		if !oka || !okb {
			return c.sigElemEq(a, b)
		}
		return c.sigExprEq(ap.X, a, bp.X, b)
	case KindStruct:
		as, oka := aa.(*ast.StructType)
		bs, okb := bb.(*ast.StructType)
		if !oka || !okb {
			return TypIdentical(a, b)
		}
		return c.structTypEq(as, a, bs, b)
	}
	return TypIdentical(a, b)
}

// SetStructShape fills td's struct shape (Kind/Fields/FTags/EmbedIdx/
// EmbedSpecs) from an ast.StructType — embedded fields record their
// type expression in EmbedSpecs and their index in EmbedIdx.
func SetStructShape(td *TypeDef, t *ast.StructType) {
	td.Kind = KindStruct
	td.FTags = StructFieldTags(t)
	for _, f := range t.Fields.List {
		if len(f.Names) == 0 {
			td.EmbedSpecs = append(td.EmbedSpecs, f.Type)
			td.EmbedIdx = append(td.EmbedIdx, len(td.Fields))
			td.Fields = append(td.Fields, AnonFieldName(f.Type))
			continue
		}
		for _, n := range f.Names {
			td.Fields = append(td.Fields, n.Name)
		}
	}
}

// SetInterfaceShape fills td's interface shape (Kind/MReqs/IEmbeds)
// from an ast.InterfaceType — embedded elements go to IEmbeds.
func SetInterfaceShape(td *TypeDef, t *ast.InterfaceType) {
	td.Kind = KindInterface
	for _, m := range t.Methods.List {
		if len(m.Names) == 0 {
			td.IEmbeds = append(td.IEmbeds, m.Type)
			continue
		}
		for _, n := range m.Names {
			td.MReqs = append(td.MReqs, n.Name)
		}
	}
}

// TypeExpr returns the type expression a typedef spells — its Anon,
// or the declared underlying type for a Spec-carrying typedef.
func TypeExpr(td *TypeDef) ast.Expr {
	if td == nil {
		return nil
	}
	if td.Anon != nil {
		return td.Anon
	}
	if td.Spec != nil {
		return td.Spec.Type
	}
	return nil
}

// sigAnonOf is [TypeDef.TypeExpr] kept for internal callers.
func sigAnonOf(td *TypeDef) ast.Expr { return TypeExpr(td) }

// ifaceTypEq compares two interface typedefs as method SETS: member
// order never decides identity, embedded requirements flatten through
// the engine's requirement hooks, and the predeclared `any` IS the
// empty interface. A named interface keeps decl-site identity — `I`
// and `interface{ M() }` are different types even when I declares
// exactly M(). Members whose signature cannot be recovered (facade
// requirements) compare by name alone, matching the name-only pass.
func (c sigComparer) ifaceTypEq(a, b *TypeDef) bool {
	if sigNamedIface(a) || sigNamedIface(b) {
		return c.namedTypEq(a, b)
	}
	ra, errA := c.res.IfaceReqs(a)
	rb, errB := c.res.IfaceReqs(b)
	if errA != nil || errB != nil {
		return TypIdentical(a, b)
	}
	if len(ra) != len(rb) {
		return false
	}
	sa, errA := c.res.IfaceSigs(a)
	sb, errB := c.res.IfaceSigs(b)
	if errA != nil || errB != nil {
		return TypIdentical(a, b)
	}
	for m := range ra {
		if !rb[m] {
			return false
		}
		fa, oka := sa[m]
		fb, okb := sb[m]
		if c.strict && oka != okb {
			return false
		}
		if oka && okb && !c.sigIdentical(fa, fb) {
			return false
		}
	}
	return true
}

// sigNamedIface reports whether td is a NAMED interface for identity
// purposes — everything named except the predeclared `any`, which is
// defined as the alias of interface{} and so IS the anonymous empty
// interface (user code cannot reach here with its own `any`: a
// declared `type any ...` typedef carries a Spec, and an alias peels
// before this check).
func sigNamedIface(td *TypeDef) bool {
	if td.Name == "" {
		return false
	}
	return td.Name != "any" || td.Spec != nil || td.Pkg != nil || td.Anon != nil || len(td.MReqs) != 0 || len(td.IEmbeds) != 0
}

// namedTypEq is TypIdentical's named-typedef judgment with
// instantiation binds compared semantically: Pair[A] and Pair[int]
// name the same instantiation when A = int. Decl-site identity for
// func-local types is untouched — Spec equality still decides.
func (c sigComparer) namedTypEq(a, b *TypeDef) bool {
	// CloneUncached: a `*a` copy races with the atomic cache Stores
	// (fieldTypes, ifaceReqs, hostType, typeTag).
	ca, cb := CloneUncached(a), CloneUncached(b)
	ca.Binds, cb.Binds = nil, nil
	if !TypIdentical(ca, cb) {
		return false
	}
	return c.bindsEqSig(a.Binds, b.Binds)
}

// bindsEqSig compares instantiation bindings like bindsEq but through
// sigTypEq — an argument spelled by alias identifies with its target.
func (c sigComparer) bindsEqSig(a, b map[string]Value) bool {
	return bindsEqBy(a, b, c.bindArgEqSig)
}

func (c sigComparer) bindArgEqSig(a, b Value) bool {
	at, aok := a.(*TypeDef)
	bt, bok := b.(*TypeDef)
	if aok != bok {
		return false
	}
	if !aok {
		return a == b
	}
	return c.sigTypEq(at, bt)
}

// sigFieldListEq compares two signature field lists pairwise — `a, b
// int` expands to two int params like typFieldSpellings does, and
// parameter names never decide identity.
func (c sigComparer) sigFieldListEq(fa *ast.FieldList, ca *TypeDef, fb *ast.FieldList, cb *TypeDef) bool {
	ea := syntax.FieldTypes(fa)
	eb := syntax.FieldTypes(fb)
	if len(ea) != len(eb) {
		return false
	}
	for i := range ea {
		if !c.sigExprEq(ea[i], ca, eb[i], cb) {
			return false
		}
	}
	return true
}

// sigExprEq compares two type expressions written in different
// declaration contexts: each resolves through the engine to a typedef
// and compares by sigTypEq; anything unresolvable falls back to the
// identity spelling. A variadic ellipsis is part of the signature —
// func(...T) is never func([]T).
func (c sigComparer) sigExprEq(ea ast.Expr, ca *TypeDef, eb ast.Expr, cb *TypeDef) bool {
	ea, eb = sigParenOff(ea), sigParenOff(eb)
	ae, aIs := ea.(*ast.Ellipsis)
	be, bIs := eb.(*ast.Ellipsis)
	if aIs != bIs {
		return false
	}
	if aIs {
		return c.sigExprEq(ae.Elt, ca, be.Elt, cb)
	}
	// ResolveType peels `*T` to T — right for method sets, wrong for
	// identity (`*int` is not `int`). A spelled pointer never reaches
	// it: mint the anonymous typedef instead, so *T vs U compares the
	// pointer against whatever U resolves to (an alias still peels to
	// *T and identifies).
	sa, aStar := ea.(*ast.StarExpr)
	sb, bStar := eb.(*ast.StarExpr)
	if aStar && bStar {
		return c.sigExprEq(sa.X, ca, sb.X, cb)
	}
	if aStar || bStar {
		star, sctx, other, octx := sa, ca, eb, cb
		if !aStar {
			star, sctx, other, octx = sb, cb, ea, ca
		}
		ta := &TypeDef{Kind: KindPointer, Anon: star, Pkg: sctx.Pkg, File: sctx.File, Binds: sctx.Binds, LocalTypes: sctx.LocalTypes}
		if tb, errB := c.res.ResolveType(octx, other); errB == nil && tb != nil {
			return c.sigTypEq(ta, tb)
		}
		return TypSpelling(ea, ca) == TypSpelling(eb, cb)
	}
	if ta, errA := c.res.ResolveType(ca, ea); errA == nil && ta != nil {
		if tb, errB := c.res.ResolveType(cb, eb); errB == nil && tb != nil {
			return c.sigTypEq(ta, tb)
		}
	}
	return TypSpelling(ea, ca) == TypSpelling(eb, cb)
}

// sigParenOff unwraps parenthesization — `(*T)` (and `((*T))`) spells
// the same type as `*T` — so the StarExpr check above sees through.
func sigParenOff(e ast.Expr) ast.Expr {
	for {
		if p, ok := e.(*ast.ParenExpr); ok {
			e = p.X
			continue
		}
		return e
	}
}

// sigElemOf resolves the element typedef of a container typedef whose
// Anon cannot spell it — a synthesized `*T`, `[]T` or `chan T` that
// carries Elem, or one resolvable through the ElemOf hook.
func (c sigComparer) sigElemOf(td *TypeDef) *TypeDef {
	if td.Elem != nil {
		return td.Elem
	}
	if et, err := c.res.ElemOf(td); err == nil {
		return et
	}
	return nil
}

// sigElemEq compares element-carrying container typedefs — the
// fallback when one side cannot spell its shape as an AST.
func (c sigComparer) sigElemEq(a, b *TypeDef) bool {
	ea, eb := c.sigElemOf(a), c.sigElemOf(b)
	if ea == nil || eb == nil {
		return TypIdentical(a, b)
	}
	return c.sigTypEq(ea, eb)
}

// structTypEq compares two struct type ASTs field by field — names,
// types and tags in declaration order. `struct{ A }` and `struct{ T }`
// differ even when A is T's alias, since the embedded field keeps the
// written name; the field TYPE still compares semantically, so
// `struct{ x A }` and `struct{ x int }` are one type when A = int.
func (c sigComparer) structTypEq(sa *ast.StructType, ca *TypeDef, sb *ast.StructType, cb *TypeDef) bool {
	fa := sigStructFields(sa.Fields)
	fb := sigStructFields(sb.Fields)
	if len(fa) != len(fb) {
		return false
	}
	for i := range fa {
		if fa[i].name != fb[i].name || fa[i].embedded != fb[i].embedded {
			return false
		}
		if structTagKey(fa[i].tag) != structTagKey(fb[i].tag) {
			return false
		}
		if !c.sigExprEq(fa[i].typ, ca, fb[i].typ, cb) {
			return false
		}
	}
	return true
}

// sigStructField is one flattened struct field for identity compare.
type sigStructField struct {
	name string
	typ  ast.Expr
	tag  *ast.BasicLit

	embedded bool
}

// sigStructFields expands a struct's field list like sigFieldExprs,
// keeping each field's name — embedded fields take the written type
// name like embedFieldName does.
func sigStructFields(fl *ast.FieldList) []sigStructField {
	if fl == nil {
		return nil
	}
	var out []sigStructField
	for _, f := range fl.List {
		if len(f.Names) == 0 {
			out = append(out, sigStructField{name: AnonFieldName(f.Type), typ: f.Type, tag: f.Tag, embedded: true})
			continue
		}
		for _, n := range f.Names {
			out = append(out, sigStructField{name: n.Name, typ: f.Type, tag: f.Tag})
		}
	}
	return out
}

// sigLenEq compares array-length expressions for identity, mirroring
// typLenName: literals by value, named lengths by name — a named const
// is not folded, so [N]T and [3]T stay distinct here as they do in
// TypSpelling.
func sigLenEq(a, b ast.Expr) bool {
	return TypLenName(a) == TypLenName(b)
}

// importClauseName resolves a file import's package clause name — the
// qualifier Go's type display uses regardless of the local import alias
// (`import o "x/odd"` where odd's clause is `package weird` displays
// `weird.T`). Returns "" when the import cannot be materialized (the
// caller falls back to the import-path basename).
func importClauseName(pkg *Package, file *syntax.File, alias string) string {
	if pkg == nil || file == nil {
		return ""
	}
	scopes := pkg.Scopes
	if scopes == nil {
		return ""
	}
	im := scopes[file][alias]
	if im == nil {
		// matched by its package clause (typImportPath's fallback): the
		// qualifier already is the clause name.
		for _, ref := range pkg.Imports[file] {
			if ref.Alias == "" {
				if ImportPackageName(ref) == alias {
					return alias
				}
			}
		}
		return ""
	}
	p, err := MaterializeImport(im)
	if err != nil || p == nil {
		return ""
	}
	return p.Name
}

// DisplayName renders td the way Go prints the type to the user —
// reflect.Type.String(), %T, and runtime panic text all share it: the
// qualifier is the declaring package's clause name, anonymous types
// spell canonically (`struct { f int }`, `interface { M() }`), and the
// predeclared aliases fold to their canonical types (byte→uint8).
// instArgsSpelling renders an instantiated generic's type arguments the
// way Go's Type.String does — `Pair[string,int]` keeps its binds in
// declaration order — and reports "" for unbound typedefs or binds that
// cannot spell every declared parameter.
func instArgsSpelling(td *TypeDef) string {
	if len(td.Binds) == 0 || (len(td.TParams) == 0 && len(td.OuterArgs) == 0) {
		return ""
	}
	outer, own := InstArgs(td)
	var b strings.Builder
	b.WriteByte('[')
	for i, a := range outer {
		otd, ok := a.Value.(*TypeDef)
		if !ok {
			return ""
		}
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(instArgName(otd))
	}
	if len(outer) > 0 && len(own) > 0 {
		b.WriteByte(';')
	}
	for i, a := range own {
		btd, isTd := a.Value.(*TypeDef)
		if !a.Bound || !isTd {
			return ""
		}
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(instArgName(btd))
	}
	b.WriteByte(']')
	return b.String()
}

// withInstArgs returns a clone of td flagged as spelled inside an
// instantiation's arg list — the only position gc decorates a
// function-local type's name with its `·gen` decl index
// (`main.T[main.L0·1]`); the head name of a spelled type stays bare
// (`main.T[...]`, `main.L0`).
func withInstArgs(td *TypeDef) *TypeDef {
	ad := CloneUncached(td)
	ad.inInstArgs = true
	return ad
}

// instArgName spells a typedef inside an instantiation's arg list (see
// withInstArgs for the `·gen` rule).
func instArgName(td *TypeDef) string {
	return DisplayName(withInstArgs(td))
}

// InstArg is one type argument of a generic typedef. Bound is false for a type parameter that has no
// argument yet; Value is then nil.
type InstArg struct {
	Value Value
	Bound bool
}

// InstArgs returns td's type arguments in declaration order: outer holds
// those of the enclosing generic function, for a type declared inside
// one (always bound), and own holds one entry per type parameter of td.
// Go prints them as `T[outer;own]`.
func InstArgs(td *TypeDef) (outer, own []InstArg) {
	for _, ov := range td.OuterArgs {
		outer = append(outer, InstArg{Value: ov, Bound: true})
	}
	for _, p := range td.TParams {
		bv, ok := td.Binds[p]
		own = append(own, InstArg{Value: bv, Bound: ok})
	}
	return outer, own
}

// DisplayName returns the name Go's reflect.Type.String would print for
// td, such as "main.T", "[]int" or "*main.T", qualifying declared names
// by package name. A nil td gives "<nil>".
// hostElemTypedef finds the typedef carrying a host type identity in
// an element chain — a slice's Elem may be a pointer typedef whose own
// Elem holds the HostIdent ([]*inspect.File).
func hostElemTypedef(td *TypeDef) *TypeDef {
	for td != nil {
		if td.HostIdent != nil {
			return td
		}
		td = td.Elem
	}
	return nil
}

// AnonEltQualified reports whether an anonymous-composite element
// expression is already package-qualified ([]pkg.T, []*pkg.T, chan
// pkg.T) — a bare ast.Ident loses the package, a SelectorExpr (or any
// other shape) keeps it. Bound facades stamp their script-visible
// spelling ([]reflect.Value) while the element's host identity is an
// internal type (*minireflect.RValue): a qualified anon wins over
// that identity, a bare one loses to it.
func AnonEltQualified(e ast.Expr) bool {
	for {
		switch x := e.(type) {
		case *ast.StarExpr:
			e = x.X
		case *ast.ParenExpr:
			e = x.X
		case *ast.Ident:
			// a facade's anon keeps the script-visible dotted name
			// inside a single ident ("reflect.Value" stands for the
			// internal *minireflect.RValue): a dotted ident already
			// names its package, a plain one needs the element's.
			return strings.Contains(x.Name, ".")
		default:
			return true
		}
	}
}

func DisplayName(td *TypeDef) string {
	if td == nil {
		return "<nil>"
	}
	if td.Name != "" {
		name := td.Name
		if td.Pkg != nil && td.Pkg.Name != "" {
			// semantics: hint — the qualifier spelling is display-only,
			// though its wording must still match gc's.
			// the qualifier is the package's declared NAME — prefer the
			// file's own package clause when available (a dir-loaded
			// package's Pkg.Name can be a synthesized import path).
			pkg := td.Pkg.Name
			if td.File != nil && td.File.AST != nil && td.File.AST.Name != nil {
				pkg = td.File.AST.Name.Name
			}
			if strings.HasPrefix(td.Name, td.Pkg.Path+".") {
				name = pkg + "." + td.Name[len(td.Pkg.Path)+1:]
			} else if i := strings.LastIndex(td.Name, "."); i >= 0 {
				name = pkg + td.Name[i:]
			} else {
				name = pkg + "." + td.Name
			}
		} else if i := strings.LastIndex(td.Name, "/"); i >= 0 {
			// a bound typedef's identity name is "pkgpath.Name" — display
			// keeps the last element like Go's package-name qualifier.
			name = td.Name[i+1:]
		} else if td.Pkg == nil && td.Spec == nil {
			// reflect spells the predeclared aliases by their canonical
			// types: `byte` prints `uint8`, `rune` prints `int32`.
			switch td.Name {
			case "byte":
				name = "uint8"
			case "rune":
				name = "int32"
			case "any":
				name = "interface {}"
			}
		}
		s := name + instArgsSpelling(td)
		if td.inInstArgs && td.Gen > 0 {
			s += "·" + strconv.Itoa(td.Gen)
		}
		return s
	}
	// A pointer synthesized around a concrete pointee typedef prefers the
	// typedef over its Anon spelling: the Anon selector names the decl
	// site (`*main.L0`) while the pointee clone carries the enclosing
	// instantiation's args (`*main.L0[int]`).
	if td.Kind == KindPointer && td.Elem != nil {
		elem := td.Elem
		if td.inInstArgs && !elem.inInstArgs {
			elem = withInstArgs(elem)
		}
		return "*" + DisplayName(elem)
	}
	// a host element's identity outranks the bare anon spelling:
	// AnonExprOf spells a named element unqualified ([]DirEntry where
	// gc prints []fs.DirEntry) while Elem keeps the host package's
	// name — through a pointer wrapper too ([]*inspect.File, not
	// []*File). Maps spell the key through the anon expression — the
	// typedef has no key slot, so a named host key still spells bare.
	if td.Elem != nil && hostElemTypedef(td.Elem) != nil {
		switch td.Kind {
		case KindChan:
			pre := "chan "
			qualified := false
			if ct, isChan := td.Anon.(*ast.ChanType); isChan {
				qualified = AnonEltQualified(ct.Value)
				switch ct.Dir {
				case ast.RECV:
					pre = "<-chan "
				case ast.SEND:
					pre = "chan<- "
				}
			}
			if !qualified {
				return pre + DisplayName(td.Elem)
			}
		case KindSlice:
			at, isArr := td.Anon.(*ast.ArrayType)
			if !isArr {
				return "[]" + DisplayName(td.Elem)
			}
			if !AnonEltQualified(at.Elt) {
				if at.Len == nil {
					return "[]" + DisplayName(td.Elem)
				}
				// a host array spells the same element preference with
				// its length in front ([3]fs.DirEntry).
				return "[" + TypLenName(at.Len) + "]" + DisplayName(td.Elem)
			}
		case KindMap:
			// the anon spelling carries the key; a named element still
			// wants the host package's name (map[string]fs.DirEntry).
			if mt, isMap := td.Anon.(*ast.MapType); isMap && !AnonEltQualified(mt.Value) {
				return "map[" + TypGoSpelling(mt.Key, td) + "]" + DisplayName(td.Elem)
			}
		}
	}
	anon := TypeExpr(td)
	if anon != nil {
		// synthesized composites keep an identity-path qualifier in
		// their Anon selector (*<dir>/x.T); Go's Type.String requalifies
		// it by the declaring package's clause name (*main.T). Borrow
		// the element's package context for display only — identity
		// spelling (TypSpelling/keyOf) keeps running on td itself.
		cd := CloneUncached(td)
		for at := td; cd.Pkg == nil && at.Elem != nil; at = at.Elem {
			cd.Pkg = at.Elem.Pkg
			cd.File = at.Elem.File
		}
		return TypGoSpelling(anon, cd)
	}
	if td.Elem != nil {
		elem := td.Elem
		if td.inInstArgs && !elem.inInstArgs {
			elem = withInstArgs(elem)
		}
		switch td.Kind {
		case KindPointer:
			return "*" + DisplayName(elem)
		case KindSlice:
			return "[]" + DisplayName(elem)
		case KindMap:
			return "map[?]" + DisplayName(elem)
		case KindChan:
			return "chan " + DisplayName(elem)
		case KindInterface:
			return "interface {}"
		}
	}
	return "<unnamed>"
}

// goFuncSig renders a signature as `(params) results` with Go's spacing:
// params are `, `-joined types (names dropped), zero results render
// nothing, a single result goes unparenthesized, and several wrap in
// parens. `func(int) int` is `func` + `(int) int`.
func goFuncSig(t *ast.FuncType, ctx *TypeDef) string {
	var sb strings.Builder
	sb.WriteString("(")
	sb.WriteString(goFieldSpellings(t.Params, ctx))
	sb.WriteString(")")
	if t.Results == nil || len(t.Results.List) == 0 {
		return sb.String()
	}
	nr := 0
	for _, f := range t.Results.List {
		if n := len(f.Names); n > 0 {
			nr += n
		} else {
			nr++
		}
	}
	res := goFieldSpellings(t.Results, ctx)
	if nr > 1 {
		sb.WriteString(" (" + res + ")")
	} else {
		sb.WriteString(" " + res)
	}
	return sb.String()
}

// instHead spells an instantiation's head (`T` in `T[A]`): the head
// name never carries a `·gen` suffix or the enclosing args — a local
// head's `[outer;own]` bracket carries them instead — so it spells
// with a flagless, display-context-free copy of ctx.
func instHead(x ast.Expr, ctx *TypeDef) string {
	if ctx == nil {
		return TypGoSpelling(x, ctx)
	}
	hc := CloneUncached(ctx)
	hc.inInstArgs = false
	hc.OuterSpell = nil
	return TypGoSpelling(x, hc)
}

// localHeadTypedef resolves a head ident in an instantiation context:
// a bound type parameter first, then a declared function-local type.
func localHeadTypedef(ctx *TypeDef, name string) *TypeDef {
	if btd := boundTypedef(ctx.Binds, name); btd != nil {
		return btd
	}
	return ctx.LocalTypes[name]
}

// outerSpellPrefix spells the enclosing instantiation's resolved args
// that lead a function-local head's bracket — gc spells `U[int]` inside
// F[int] as `main.U[int;int]·3`, the `int;` coming from the enclosing
// instantiation. Empty for non-local heads or context-free spellings.
func outerSpellPrefix(x ast.Expr, ctx *TypeDef) string {
	if ctx == nil || len(ctx.OuterSpell) == 0 {
		return ""
	}
	id, ok := ast.Unparen(x).(*ast.Ident)
	if !ok {
		return ""
	}
	btd := localHeadTypedef(ctx, id.Name)
	if btd == nil || !btd.Local {
		return ""
	}
	var sb strings.Builder
	for i, a := range ctx.OuterSpell {
		otd, ok := a.(*TypeDef)
		if !ok {
			return ""
		}
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(instArgName(otd))
	}
	sb.WriteByte(';')
	return sb.String()
}

// instArgGoSpelling spells an instantiation's type argument: inside an
// arg list every function-local type carries its `·gen` index.
func instArgGoSpelling(x ast.Expr, ctx *TypeDef) string {
	if ctx == nil {
		return TypGoSpelling(x, ctx)
	}
	return TypGoSpelling(x, withInstArgs(ctx))
}

// instArgSuffix returns the `·gen` marker gc appends after the brackets
// of a function-local instantiation spelled inside an arg list —
// `main.T[main.U[int]·3]`. Empty outside arg context or for heads that
// are not a local decl (a `pkg.T[...]` selector has no gen).
func instArgSuffix(x ast.Expr, ctx *TypeDef) string {
	if ctx == nil || !ctx.inInstArgs {
		return ""
	}
	id, ok := ast.Unparen(x).(*ast.Ident)
	if !ok {
		return ""
	}
	btd := localHeadTypedef(ctx, id.Name)
	if btd != nil && btd.Gen > 0 {
		return "·" + strconv.Itoa(btd.Gen)
	}
	return ""
}

// goFieldSpellings renders a signature field list like typFieldSpellings
// but with `, ` separators, for display rather than identity.
func goFieldSpellings(fl *ast.FieldList, ctx *TypeDef) string {
	return fieldSpellings(fl, ", ", func(t ast.Expr) string { return TypGoSpelling(t, ctx) })
}

// TypUnderlyingSpelling spells td's underlying type expression (Anon,
// else the declaration's type) like [TypSpelling], ignoring channel
// direction; a typedef with neither gives its name, with byte and rune
// spelled uint8 and int32.
func TypUnderlyingSpelling(td *TypeDef) string {
	if td == nil {
		return ""
	}
	src := TypeExpr(td)
	if src != nil {
		return typSpelling(src, td, true)
	}
	return canonBasicName(td.Name)
}

// typBoundSpellingU spells an instantiated type argument: a named type
// keeps its declared identity (T=MyInt spells "pkg.MyInt", not "int"),
// an anonymous shape spells structurally. under=true renders its
// underlying type instead, since a type argument's underlying
// substitutes into the instantiated type's underlying.
func typBoundSpellingU(td *TypeDef, under bool) string {
	if under {
		return TypUnderlyingSpelling(td)
	}
	if td.Name == "any" && td.Pkg == nil {
		// T=any spells the expansion, like a literal `any` ident does —
		// map[K]V with V=any must match map[string]interface{}.
		return "interface{}"
	}
	if td.Name != "" {
		if td.Pkg != nil {
			// a host-bound td's Name is already "pkgpath.Name"
			if strings.HasPrefix(td.Name, td.Pkg.Path+".") {
				return td.Name
			}
			return td.Pkg.Path + "." + td.Name
		}
		return canonBasicName(td.Name)
	}
	src := TypeExpr(td)
	if src != nil {
		return TypSpelling(src, td)
	}
	return fmt.Sprintf("%p", td)
}

// boundTypedef returns the typedef a type parameter binds to, if any.
func boundTypedef(binds map[string]Value, name string) *TypeDef {
	if binds == nil {
		return nil
	}
	if bv, ok := binds[name]; ok {
		if btd, ok := bv.(*TypeDef); ok {
			return btd
		}
	}
	return nil
}

// typFieldSpellings renders a signature field list as its comma-joined
// type spellings — `a, b int` contributes `int,int` since parameter
// names are not part of a func type's identity.
func typFieldSpellings(fl *ast.FieldList, ctx *TypeDef, under bool) string {
	return fieldSpellings(fl, ",", func(t ast.Expr) string { return typSpelling(t, ctx, under) })
}

// fieldSpellings spells each field type of fl joined by sep.
func fieldSpellings(fl *ast.FieldList, sep string, spell func(ast.Expr) string) string {
	if fl == nil {
		return ""
	}
	var parts []string
	for _, t := range syntax.FieldTypes(fl) {
		parts = append(parts, spell(t))
	}
	return strings.Join(parts, sep)
}

// TypLenName renders an array-length expression inside a type-identity
// spelling — the `3` of `[3]int`, a named const, or `...`.
func TypLenName(e ast.Expr) string {
	switch l := e.(type) {
	case nil:
		return ""
	case *ast.BasicLit:
		return l.Value
	case *ast.Ident:
		return l.Name
	case *ast.Ellipsis:
		return "..."
	}
	return fmt.Sprintf("%T", e)
}

// predeclaredTypeName reports whether name is a predeclared type-ish
// identifier — basic types, aliases (byte, rune) and pseudo-types
// (error, any, comparable) — which never carry a package qualifier.
func predeclaredTypeName(name string) bool {
	return syntax.IsPredeclaredType(name)
}

// typImportPath resolves a file-local import alias (explicit or the
// basename-derived default) to its import path. An unaliased import
// whose package clause differs from the path's last element
// (gopkg.in/yaml.v3 declares yaml) is found by materializing it, like
// the VM's global resolution does.
func typImportPath(pkg *Package, file *syntax.File, alias string) string {
	if file == nil {
		return ""
	}
	for _, im := range file.Imports {
		if im.LocalName() == alias {
			return im.Path
		}
	}
	if pkg != nil {
		for _, ref := range pkg.Imports[file] {
			if ref.Alias != "" {
				continue
			}
			if ImportPackageName(ref) == alias {
				return ref.Path
			}
		}
	}
	return ""
}

// ArrayLenNodes lists the array types inside the type expression e whose
// length is an expression rather than a literal, in depth-first order;
// `[]T`, `[3]T` and `[...]T` yield nothing. The compiler emits each
// node's length evaluation followed by OpFoldArrayLen naming that node,
// which publishes the value through [FoldArrayLen].
func ArrayLenNodes(e ast.Expr) []*ast.ArrayType {
	var out []*ast.ArrayType
	var walk func(e ast.Expr)
	var walkList func(fl *ast.FieldList)
	walk = func(e ast.Expr) {
		switch t := e.(type) {
		case *ast.ArrayType:
			switch t.Len.(type) {
			case nil, *ast.BasicLit, *ast.Ellipsis:
			default:
				out = append(out, t)
			}
			walk(t.Elt)
		case *ast.MapType:
			walk(t.Key)
			walk(t.Value)
		case *ast.StarExpr:
			walk(t.X)
		case *ast.ParenExpr:
			walk(t.X)
		case *ast.ChanType:
			walk(t.Value)
		case *ast.FuncType:
			walkList(t.Params)
			walkList(t.Results)
		case *ast.StructType:
			walkList(t.Fields)
		case *ast.InterfaceType:
			walkList(t.Methods)
		case *ast.Ellipsis:
			walk(t.Elt)
		case *ast.IndexExpr:
			walk(t.Index)
		case *ast.IndexListExpr:
			for _, ix := range t.Indices {
				walk(ix)
			}
		}
	}
	walkList = func(fl *ast.FieldList) {
		if fl == nil {
			return
		}
		for _, fd := range fl.List {
			walk(fd.Type)
		}
	}
	if e != nil {
		walk(e)
	}
	return out
}

// AnonPtrTypedefOf mints the *T anonymous typedef over the element's
// own twin. The qualifier spells the element's import PATH, matching
// what typSpelling produces for a declared `*T` (it resolves the
// selector's package name through the file's import table to the
// path, so a renamed import `rx "regexp"` still keys *regexp.Regexp).
func AnonPtrTypedefOf(et *TypeDef) *TypeDef {
	// the qualifier spells the element's import PATH, matching what
	// typSpelling produces for a declared `*T` (it resolves the
	// selector's package name through the file's import table to the
	// path, so a renamed import `rx "regexp"` still keys *regexp.Regexp).
	var x ast.Expr = ast.NewIdent(et.Name)
	if et.Pkg != nil && et.Pkg.Path != "" {
		if _, short, ok := strings.Cut(et.Name, "."); ok {
			x = &ast.SelectorExpr{X: ast.NewIdent(et.Pkg.Path), Sel: ast.NewIdent(short)}
		}
	} else if pkg, short, ok := strings.Cut(et.Name, "."); ok {
		x = &ast.SelectorExpr{X: ast.NewIdent(pkg), Sel: ast.NewIdent(short)}
	}
	return &TypeDef{
		Kind: KindPointer,
		Elem: et,
		Anon: &ast.StarExpr{X: x},
		Pkg:  et.Pkg,
		File: et.File,
	}
}

// HostScalarTypedefOf finds the package typedef whose HostScalar Go
// type a raw bound value carries — bound packages store typedefs as
// globals while consts bind bare host values, so the declared-type tag
// comes from matching the host type back to the typedef table.
func HostScalarTypedefOf(p *Package, v Value) *TypeDef {
	if gv, ok := v.(*GoValue); ok {
		v = gv.V
	}
	rt := reflect.TypeOf(v)
	if rt == nil {
		return nil
	}
	for _, name := range p.Globals.Names() {
		m, ok := p.Globals.Get(name)
		if !ok {
			continue
		}
		td, ok := m.(*TypeDef)
		if !ok || td.HostScalar == nil {
			continue
		}
		if reflect.TypeOf(td.HostScalar) == rt {
			return td
		}
	}
	return nil
}

// PackageTypeSpec finds the ast.TypeSpec declaring `name` inside the
// package `fn` was compiled from.
func PackageTypeSpec(fn *Function, name string) *ast.TypeSpec {
	if fn == nil || fn.Pkg == nil {
		return nil
	}
	for _, file := range fn.Pkg.Files {
		if file == nil || file.AST == nil {
			continue
		}
		for _, decl := range file.AST.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, spec := range gd.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if ok && ts.Name.Name == name {
					return ts
				}
			}
		}
	}
	return nil
}

// TypedefIdentOf reads the typedef's (or its underlying ident's) name
// when `match` accepts it — the shared shape of BasicNameOf and vm's
// sized-name lookup.
func TypedefIdentOf(td *TypeDef, match func(string) bool) string {
	if td == nil {
		return ""
	}
	if match(td.Name) {
		return td.Name
	}
	x := TypeExpr(td)
	if id, ok := x.(*ast.Ident); ok && match(id.Name) {
		return id.Name
	}
	return ""
}
