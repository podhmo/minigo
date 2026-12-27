package runtime

import (
	"fmt"
	"go/ast"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/syntax"
)

// TypeTag spells td so that two typedefs have equal tags exactly when
// they denote the same type. Map keys compare types by it and type
// descriptors are interned by it. Named types are package path, name and
// type arguments; anonymous types spell their structure, with aliases
// replaced by their targets and interfaces as their flattened, sorted
// method set.
//
// Aliases of other packages, embedded interfaces and method signatures
// need lookups, which go through the resolver of td's package
// ([PackageInstance.Types]). Without one the tag keeps the source form.
//
// The tag is memoized on the typedef: a struct or array map key asks for
// it on every access.
func TypeTag(td *TypeDef) string { return typeTagOf(td) }

func typeTagOf(td *TypeDef) string {
	if td == nil {
		return "?"
	}
	if s, ok := td.typeTag.Load().(string); ok {
		return s
	}
	var t typeTagger
	s := t.typedef(td)
	if !t.partial {
		td.typeTag.Store(s)
	}
	return s
}

// typeTagger walks one type. active holds the interface literals being
// spelled: a literal that contains itself has no finite method set
// spelling, so its inner occurrence keeps a marker. partial is set when
// a later walk may answer better: an array length that is not evaluated
// yet, or an embedded interface that did not resolve.
type typeTagger struct {
	active  map[*ast.InterfaceType]bool
	partial bool
}

func (t *typeTagger) typedef(td *TypeDef) string {
	if td == nil {
		return "?"
	}
	if s, ok := td.typeTag.Load().(string); ok {
		return s
	}
	if td.Kind == KindAlias && td.Anon != nil && len(td.TParams) == 0 {
		return t.expr(td.Anon, td)
	}
	if td.Name != "" {
		return t.named(td)
	}
	if x := TypeExpr(td); x != nil {
		return t.expr(x, td)
	}
	if td.Kind == KindPointer && td.Elem != nil {
		if td.Elem.HostIdent != nil {
			return "*" + hostTypeTag(td.Elem.HostIdent)
		}
		return "*" + t.typedef(td.Elem)
	}
	if td.Kind == KindSlice && td.Elem != nil {
		return "[]" + t.typedef(td.Elem)
	}
	if td.Kind == KindArray && td.Elem != nil {
		return "[" + arrayShapeLenString(td) + "]" + t.typedef(td.Elem)
	}
	return fmt.Sprintf("%p", td)
}

func (t *typeTagger) named(td *TypeDef) string {
	if td.Pkg == nil && td.Spec == nil {
		if td.Name == "any" {
			return "interface{}"
		}
		return canonBasicName(td.Name)
	}
	name := qualifiedTypeName(td.Pkg, td.Name)
	if td.Local && td.Spec != nil {
		// func-local `type C chan int` decls share the pkg+name
		// tag across scopes — Go gives each decl its own type, so
		// the decl position splits them.
		pos := td.Spec.Name.Pos()
		if td.Pkg != nil && td.Pkg.Fset != nil {
			name = fmt.Sprintf("%s@%s", name, td.Pkg.Fset.Position(pos))
		} else {
			name = fmt.Sprintf("%s@%d", name, pos)
		}
	}
	params := td.TParams
	if len(params) == 0 && td.Binds != nil {
		// a copy that dropped TParams still carries its arguments
		params = typeParamNames(td.Spec)
	}
	if len(params) == 0 && len(td.OuterArgs) == 0 {
		return name
	}
	// an instantiated generic is a different type per type args —
	// `T[struct{int}]` and `T[struct{int "x"}]` hash distinct like Go.
	// Outer args are part of a func-local generic's identity too (the
	// `X` of `type X int` inside F[T] differs per instantiation).
	args := make([]string, 0, len(params)+len(td.OuterArgs))
	for _, p := range params {
		atd, _ := td.Binds[p].(*TypeDef)
		args = append(args, t.typedef(atd))
	}
	for _, a := range td.OuterArgs {
		atd, _ := a.(*TypeDef)
		args = append(args, t.typedef(atd))
	}
	return name + "[" + strings.Join(args, ",") + "]"
}

// qualifiedTypeName joins a declared name to its package's path. The name
// of a host-bound type may already carry the path or the package name.
func qualifiedTypeName(p *Package, name string) string {
	if p == nil || p.Path == "" {
		return name
	}
	name = strings.TrimPrefix(name, p.Path+".")
	if p.Name != "" {
		name = strings.TrimPrefix(name, p.Name+".")
	}
	return p.Path + "." + name
}

func (t *typeTagger) expr(e ast.Expr, ctx *TypeDef) string {
	switch x := e.(type) {
	case *ast.Ident:
		return t.ident(x, ctx)
	case *ast.ParenExpr:
		return t.expr(x.X, ctx)
	case *ast.StarExpr:
		return "*" + t.expr(x.X, ctx)
	case *ast.ArrayType:
		if x.Len == nil {
			return "[]" + t.expr(x.Elt, ctx)
		}
		n := ArrayLenExpr(ctx.Pkg, x)
		if _, ok := n.(*ast.BasicLit); !ok {
			// resolving the type evaluates and records its constant length
			if res := tagResolver(ctx); res != nil {
				if _, err := res.ResolveType(ctx, x); err == nil {
					n = ArrayLenExpr(ctx.Pkg, x)
				}
			}
		}
		if _, ok := n.(*ast.BasicLit); !ok {
			t.partial = true
		}
		return "[" + arrayLenTag(n) + "]" + t.expr(x.Elt, ctx)
	case *ast.Ellipsis:
		return "..." + t.expr(x.Elt, ctx)
	case *ast.MapType:
		return "map[" + t.expr(x.Key, ctx) + "]" + t.expr(x.Value, ctx)
	case *ast.ChanType:
		return chanTag(x.Dir, t.expr(x.Value, ctx))
	case *ast.SelectorExpr:
		id, ok := x.X.(*ast.Ident)
		if !ok {
			return t.expr(x.X, ctx) + "." + x.Sel.Name
		}
		ref := importRefOf(ctx.Pkg, ctx.File, id.Name)
		if ref != nil {
			if p, err := MaterializeImport(ref); err == nil && p != nil {
				if target, actx := pkgAliasTarget(p, x.Sel.Name); target != nil {
					return t.expr(target, actx)
				}
			}
			return ref.Path + "." + x.Sel.Name
		}
		if p := typImportPath(ctx.Pkg, ctx.File, id.Name); p != "" {
			return p + "." + x.Sel.Name
		}
		return id.Name + "." + x.Sel.Name
	case *ast.IndexExpr:
		return t.instance(x.X, []ast.Expr{x.Index}, ctx)
	case *ast.IndexListExpr:
		return t.instance(x.X, x.Indices, ctx)
	case *ast.StructType:
		return t.structType(x, ctx)
	case *ast.InterfaceType:
		return t.interfaceType(x, ctx)
	case *ast.FuncType:
		return "func" + t.signature(x, ctx)
	}
	return fmt.Sprintf("%T", e)
}

func (t *typeTagger) ident(x *ast.Ident, ctx *TypeDef) string {
	// a local type shadows the type parameters of the function around it
	if ltd := ctx.LocalTypes[x.Name]; ltd != nil {
		if ltd.Local && len(ltd.OuterArgs) == 0 && len(ctx.OuterSpell) > 0 {
			// a type declared in a generic function is one type per
			// instantiation of the function
			ltd = CloneUncached(ltd)
			ltd.OuterArgs = ctx.OuterSpell
		}
		return t.typedef(ltd)
	}
	if btd := boundTypedef(ctx.Binds, x.Name); btd != nil {
		// a type argument is spelled apart from the type it is used in:
		// in I[I[int]] the inner I is no recursion
		active := t.active
		t.active = nil
		defer func() { t.active = active }()
		return t.typedef(btd)
	}
	if declaresType(ctx.Pkg, x.Name) {
		if target, actx := pkgAliasTarget(ctx.Pkg, x.Name); target != nil {
			return t.expr(target, actx)
		}
		return qualifiedTypeName(ctx.Pkg, x.Name)
	}
	if x.Name == "any" {
		return "interface{}"
	}
	if predeclaredTypeName(x.Name) {
		return canonBasicName(x.Name)
	}
	if p := dotImportOf(ctx.Pkg, ctx.File, x.Name); p != nil {
		if target, actx := pkgAliasTarget(p, x.Name); target != nil {
			return t.expr(target, actx)
		}
		return qualifiedTypeName(p, x.Name)
	}
	return qualifiedTypeName(ctx.Pkg, x.Name)
}

// instance spells `head[args]`; a generic alias spells its target with
// the arguments in place of its type parameters.
func (t *typeTagger) instance(head ast.Expr, args []ast.Expr, ctx *TypeDef) string {
	if target, params, actx := genericAliasOf(head, ctx); target != nil && len(params) == len(args) {
		binds := make(map[string]Value, len(actx.Binds)+len(params))
		for n, v := range actx.Binds {
			binds[n] = v
		}
		for i, n := range params {
			binds[n] = &TypeDef{
				Anon: args[i], Pkg: ctx.Pkg, File: ctx.File, Binds: ctx.Binds,
				LocalTypes: ctx.LocalTypes, OuterSpell: ctx.OuterSpell,
			}
		}
		locals := maps.Clone(actx.LocalTypes)
		for _, n := range params {
			delete(locals, n) // the alias's own parameters are the inner scope
		}
		return t.expr(target, &TypeDef{Pkg: actx.Pkg, File: actx.File, Binds: binds, LocalTypes: locals, OuterSpell: actx.OuterSpell})
	}
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = t.expr(a, ctx)
	}
	return t.expr(head, ctx) + "[" + strings.Join(parts, ",") + "]"
}

// genericAliasOf returns the target and type parameters of head when it
// names a `type A[T any] = ...`, with the context the target is written
// in; the target is nil for any other type.
func genericAliasOf(head ast.Expr, ctx *TypeDef) (target ast.Expr, params []string, actx *TypeDef) {
	p, name := ctx.Pkg, ""
	switch x := ast.Unparen(head).(type) {
	case *ast.Ident:
		name = x.Name
		if ltd := ctx.LocalTypes[name]; ltd != nil {
			if ltd.Kind != KindAlias {
				return nil, nil, nil
			}
			return ltd.Anon, ltd.TParams, ltd
		}
		if !declaresType(p, name) {
			p = dotImportOf(p, ctx.File, name)
		}
	case *ast.SelectorExpr:
		id, ok := x.X.(*ast.Ident)
		if !ok {
			return nil, nil, nil
		}
		ref := importRefOf(p, ctx.File, id.Name)
		if ref == nil {
			return nil, nil, nil
		}
		p, _ = MaterializeImport(ref)
		name = x.Sel.Name
	}
	if !declaresType(p, name) {
		return nil, nil, nil
	}
	decl := ConcreteIndex(p.Index).Types[name].Decl
	if decl == nil {
		return nil, nil, nil
	}
	ts, ok := decl.Spec.(*ast.TypeSpec)
	if !ok || !ts.Assign.IsValid() || ts.TypeParams == nil {
		return nil, nil, nil
	}
	return ts.Type, typeParamNames(ts), &TypeDef{Pkg: p, File: decl.File}
}

// typeParamNames lists the type parameters of a declaration in order.
func typeParamNames(ts *ast.TypeSpec) []string {
	if ts == nil || ts.TypeParams == nil {
		return nil
	}
	var names []string
	for _, f := range ts.TypeParams.List {
		for _, n := range f.Names {
			names = append(names, n.Name)
		}
	}
	return names
}

// declaresType reports whether p's source declares a type called name.
func declaresType(p *Package, name string) bool {
	return p != nil && p.Index != nil && ConcreteIndex(p.Index).Types[name] != nil
}

func (t *typeTagger) signature(ft *ast.FuncType, ctx *TypeDef) string {
	spell := func(x ast.Expr) string { return t.expr(x, ctx) }
	s := "(" + fieldSpellings(ft.Params, ",", spell) + ")"
	if res := fieldSpellings(ft.Results, ",", spell); res != "" {
		s += "(" + res + ")"
	}
	return s
}

func (t *typeTagger) structType(st *ast.StructType, ctx *TypeDef) string {
	var sb strings.Builder
	sb.WriteString("struct{")
	if st.Fields != nil {
		for _, f := range st.Fields.List {
			typ := t.expr(f.Type, ctx)
			if tag := structTagKey(f.Tag); tag != "" {
				typ += " " + tag
			}
			if len(f.Names) == 0 {
				// `struct{ T }` is not `struct{ T T }`, and an alias
				// embeds under its own name.
				name := AnonFieldName(f.Type)
				if !ast.IsExported(name) && !predeclaredTypeName(name) && ctx.Pkg != nil {
					// an unexported field belongs to its package
					name += "@" + ctx.Pkg.Path
				}
				sb.WriteString("embed " + name + " " + typ + ";")
				continue
			}
			for _, n := range f.Names {
				sb.WriteString(n.Name + " " + typ + ";")
			}
		}
	}
	sb.WriteString("}")
	return sb.String()
}

// interfaceType spells an interface literal as its method set. Without a
// resolver, or with an element that is not a method or an interface, the
// elements are spelled as written.
func (t *typeTagger) interfaceType(it *ast.InterfaceType, ctx *TypeDef) string {
	if it.Methods == nil || len(it.Methods.List) == 0 {
		return "interface{}"
	}
	if t.active[it] {
		return "interface{...}"
	}
	if t.active == nil {
		t.active = map[*ast.InterfaceType]bool{}
	}
	t.active[it] = true
	defer delete(t.active, it)
	methods, ok := t.methodSet(it, ctx)
	if !ok {
		for _, m := range it.Methods.List {
			if len(m.Names) == 0 {
				methods = append(methods, "embed "+t.expr(m.Type, ctx))
				continue
			}
			for _, n := range m.Names {
				methods = append(methods, methodKey(ctx.Pkg, n.Name)+strings.TrimPrefix(t.expr(m.Type, ctx), "func"))
			}
		}
	}
	sort.Strings(methods)
	if len(methods) == 0 {
		return "interface{}"
	}
	return "interface{" + strings.Join(methods, ";") + "}"
}

// methodSet lists the methods an interface literal requires, embedded
// ones included, as name and signature. ok is false when an embedded
// element does not resolve to an interface.
func (t *typeTagger) methodSet(it *ast.InterfaceType, ctx *TypeDef) (methods []string, ok bool) {
	embeds := false
	for _, m := range it.Methods.List {
		embeds = embeds || len(m.Names) == 0
	}
	if !embeds {
		return nil, false // the source form lists every method
	}
	res := tagResolver(ctx)
	if res == nil {
		return nil, false
	}
	set := map[string]string{}
	resolved := eachMethod(it, ctx, res, func(name string, ft *ast.FuncType, ctx *TypeDef) {
		sig := "?"
		if ft != nil {
			sig = t.signature(ft, ctx)
		}
		set[methodKey(ctx.Pkg, name)] = sig
	})
	if !resolved {
		t.partial = true
		return nil, false
	}
	for name, sig := range set {
		methods = append(methods, name+sig)
	}
	return methods, true
}

// eachMethod calls yield for the methods an interface literal requires,
// embedded ones included, with the context each signature is written in.
// The signature is nil for a bound interface that declares only method
// names. It reports false when an embedded element does not resolve to an
// interface.
func eachMethod(it *ast.InterfaceType, ctx *TypeDef, res TypeResolver, yield func(name string, ft *ast.FuncType, ctx *TypeDef)) bool {
	seen := map[*TypeDef]bool{}
	var literal func(it *ast.InterfaceType, ctx *TypeDef) bool
	var embedded func(td *TypeDef) bool
	literal = func(it *ast.InterfaceType, ctx *TypeDef) bool {
		if it.Methods == nil {
			return true
		}
		for _, m := range it.Methods.List {
			for _, n := range m.Names {
				if ft, ok := m.Type.(*ast.FuncType); ok {
					yield(n.Name, ft, ctx)
				}
			}
			if len(m.Names) > 0 {
				continue
			}
			td, err := res.ResolveType(ctx, m.Type)
			if err != nil || !embedded(td) {
				return false
			}
		}
		return true
	}
	embedded = func(td *TypeDef) bool {
		td = res.PeelAlias(td)
		if td == nil {
			return false
		}
		if seen[td] {
			return true
		}
		seen[td] = true
		if it, ok := TypeExpr(td).(*ast.InterfaceType); ok {
			return literal(it, td)
		}
		if td.IfaceBase && td.Spec != nil {
			// `type E error`
			base, err := res.ResolveType(td, td.Spec.Type)
			return err == nil && embedded(base)
		}
		if td.Kind != KindInterface {
			return false
		}
		for _, name := range td.MReqs {
			yield(name, nil, td)
		}
		return true
	}
	return literal(it, ctx)
}

// methodKey is a method's identity: an unexported one belongs to the
// package that declares it.
func methodKey(p *Package, name string) string {
	if p == nil || ast.IsExported(name) {
		return name
	}
	return p.Path + "." + name
}

// SetElemTag records the tag of a composite type that reflect built from
// the types td.Elem and, for a map, key. Its expression has no scope to
// resolve their names in.
func SetElemTag(td, key *TypeDef) {
	elem := typeTagOf(td.Elem)
	switch x := td.Anon.(type) {
	case *ast.StarExpr:
		elem = "*" + elem
	case *ast.ArrayType:
		n := ""
		if x.Len != nil {
			n = arrayLenTag(x.Len)
		}
		elem = "[" + n + "]" + elem
	case *ast.MapType:
		elem = "map[" + typeTagOf(key) + "]" + elem
	case *ast.ChanType:
		elem = chanTag(x.Dir, elem)
	default:
		return
	}
	td.typeTag.Store(elem)
}

// SetFuncTag records the tag of a func type that reflect built from its
// parameter and result types, given as their tags, for the reason
// [SetElemTag] has.
func SetFuncTag(td *TypeDef, in, out []string, variadic bool) {
	in = slices.Clone(in)
	if variadic {
		last := &in[len(in)-1]
		*last = "..." + strings.TrimPrefix(*last, "[]")
	}
	s := "func(" + strings.Join(in, ",") + ")"
	if len(out) > 0 {
		s += "(" + strings.Join(out, ",") + ")"
	}
	td.typeTag.Store(s)
}

func chanTag(dir ast.ChanDir, elem string) string {
	switch {
	case dir == ast.RECV:
		return "<-chan " + elem
	case dir == ast.SEND:
		return "chan<- " + elem
	case strings.HasPrefix(elem, "<-"):
		// `chan (<-chan T)` is not `chan<- chan T`
		return "chan (" + elem + ")"
	}
	return "chan " + elem
}

func tagResolver(ctx *TypeDef) TypeResolver {
	if ctx == nil || ctx.Pkg == nil {
		return nil
	}
	return ctx.Pkg.Types
}

// arrayLenTag is [TypLenName] with an integer literal in decimal, so
// [0x10]T is [16]T.
func arrayLenTag(e ast.Expr) string {
	if l, ok := e.(*ast.BasicLit); ok {
		if n, err := strconv.ParseInt(l.Value, 0, 64); err == nil {
			return strconv.FormatInt(n, 10)
		}
	}
	return TypLenName(e)
}

// importRefOf finds the import that binds name in file, or nil.
func importRefOf(p *Package, file *syntax.File, name string) *ImportRef {
	if ref := SynthImportRef(name); ref != nil {
		return ref
	}
	if p == nil || file == nil {
		return nil
	}
	path := typImportPath(p, file, name)
	if path == "" {
		return nil
	}
	for _, ref := range p.Imports[file] {
		// comparing the path first avoids metadata work for the
		// file's other imports
		if ref.Path != path || ref.Alias == "." || ref.Alias == "_" {
			continue
		}
		local := ref.Alias
		if local == "" {
			local = ImportPackageName(ref)
		}
		if local == name {
			return ref
		}
	}
	return nil
}

// dotImportOf returns the package whose type name a dot import brings
// into file, or nil.
func dotImportOf(p *Package, file *syntax.File, name string) *Package {
	if p == nil || file == nil {
		return nil
	}
	for _, ref := range p.Imports[file] {
		if ref.Alias != "." {
			continue
		}
		ip, err := MaterializeImport(ref)
		if err != nil || ip == nil {
			continue
		}
		// bound packages carry no AST index — their types are TypeDef
		// globals instead.
		if ipx := ConcreteIndex(ip.Index); ipx != nil {
			if d, ok := ipx.Lookup(name); ok && d.Kind == index.TypeDecl {
				return ip
			}
		} else if ip.Globals != nil {
			if v, ok := ip.Globals.Get(name); ok {
				if _, isTD := v.(*TypeDef); isTD {
					return ip
				}
			}
		}
	}
	return nil
}
