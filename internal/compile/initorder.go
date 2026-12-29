package compile

import (
	"container/heap"
	"go/ast"
	"go/token"
	"maps"
	"slices"

	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/syntax"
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

	// Exact method references key by receiver type so same-name methods do
	// not capture each other's bodies. The bare-name entries remain as the
	// conservative fallback for receivers the syntactic oracle cannot type;
	// ix.Methods is source-ordered, unlike the type map.
	methods := map[string]*index.Decl{}
	for _, md := range ix.Methods {
		if tname := index.ReceiverTypeName(md.Func.Recv); tname != "" {
			methods[tname+"."+md.Name] = md
		}
		if methods[md.Name] == nil {
			methods[md.Name] = md
		}
	}

	localScopes := map[*syntax.File]*syntax.LocalScopes{}
	scopeFor := func(file *syntax.File) *syntax.LocalScopes {
		if file == nil || file.AST == nil {
			return nil
		}
		sc := localScopes[file]
		if sc == nil {
			sc = syntax.NewLocalScopes(file.AST)
			localScopes[file] = sc
		}
		return sc
	}
	localAt := func(file *syntax.File, name string, pos token.Pos) bool {
		sc := scopeFor(file)
		return sc != nil && sc.At(name, pos)
	}

	// package-level names referenced by an AST (also covers nested func
	// literals). Locals, fields and builtins never feed a dependency, so
	// they stay out of the sets funcRefs merges transitively. Type names in
	// type positions are not value references (array lengths in those types
	// still are): without that distinction `new(term)` can chase a method
	// named term, and keyed struct literal fields can invent dependencies.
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
	// keysAreCertain reports whether literalKeysAreValues knows it: the type
	// is not of another package or left out.
	keysAreCertain := func(e ast.Expr) bool {
		switch x := ast.Unparen(e).(type) {
		case *ast.MapType, *ast.ArrayType:
			return true
		case *ast.Ident:
			return ix.Types[x.Name] != nil
		}
		return false
	}
	// The sets map a name to whether the reference is certain. A method
	// found by its name alone, and all that it refers to, is a guess.
	typeOracle := newInitTypeOracle(ix, scopeFor, typeExprName)
	var walkRefs func(ast.Node, *syntax.File, map[string]bool)
	var walkTypeRefs func(ast.Expr, *syntax.File, map[string]bool)
	walkTypeRefs = func(e ast.Expr, file *syntax.File, out map[string]bool) {
		if e == nil {
			return
		}
		fieldTypes := func(fl *ast.FieldList) {
			if fl != nil {
				for _, f := range fl.List {
					walkTypeRefs(f.Type, file, out)
				}
			}
		}
		switch x := ast.Unparen(e).(type) {
		case *ast.ArrayType:
			if x.Len != nil {
				if _, ellipsis := x.Len.(*ast.Ellipsis); !ellipsis {
					walkRefs(x.Len, file, out)
				}
			}
			walkTypeRefs(x.Elt, file, out)
		case *ast.MapType:
			walkTypeRefs(x.Key, file, out)
			walkTypeRefs(x.Value, file, out)
		case *ast.StructType:
			fieldTypes(x.Fields)
		case *ast.FuncType:
			fieldTypes(x.TypeParams)
			fieldTypes(x.Params)
			fieldTypes(x.Results)
		case *ast.InterfaceType:
			fieldTypes(x.Methods)
		case *ast.ChanType:
			walkTypeRefs(x.Value, file, out)
		case *ast.StarExpr:
			walkTypeRefs(x.X, file, out)
		case *ast.IndexExpr:
			walkTypeRefs(x.X, file, out)
			walkTypeRefs(x.Index, file, out)
		case *ast.IndexListExpr:
			walkTypeRefs(x.X, file, out)
			for _, ix := range x.Indices {
				walkTypeRefs(ix, file, out)
			}
		case *ast.Ellipsis:
			walkTypeRefs(x.Elt, file, out)
		case *ast.UnaryExpr:
			walkTypeRefs(x.X, file, out)
		case *ast.BinaryExpr:
			walkTypeRefs(x.X, file, out)
			walkTypeRefs(x.Y, file, out)
		}
	}
	typeNode := func(n ast.Node) ast.Expr {
		te, ok := n.(ast.Expr)
		if !ok {
			return nil
		}
		switch te.(type) {
		case *ast.ArrayType, *ast.MapType, *ast.StructType, *ast.FuncType,
			*ast.InterfaceType, *ast.ChanType, *ast.Ellipsis:
			return te
		}
		return nil
	}
	walkRefs = func(n ast.Node, file *syntax.File, out map[string]bool) {
		if n == nil {
			return
		}
		ast.Inspect(n, func(x ast.Node) bool {
			if te := typeNode(x); te != nil {
				walkTypeRefs(te, file, out)
				return false
			}
			switch x := x.(type) {
			case *ast.AssignStmt:
				// x := y declares x, which is no use of a package's x
				if x.Tok != token.DEFINE {
					return true
				}
				for _, e := range x.Rhs {
					walkRefs(e, file, out)
				}
				return false
			case *ast.RangeStmt:
				if x.Tok != token.DEFINE {
					return true
				}
				walkRefs(x.X, file, out)
				walkRefs(x.Body, file, out)
				return false
			case *ast.ValueSpec:
				walkTypeRefs(x.Type, file, out)
				for _, e := range x.Values {
					walkRefs(e, file, out)
				}
				return false
			case *ast.TypeSpec:
				walkTypeRefs(x.Type, file, out)
				return false
			case *ast.LabeledStmt:
				walkRefs(x.Stmt, file, out)
				return false
			case *ast.BranchStmt:
				return false
			case *ast.SelectorExpr:
				walkRefs(x.X, file, out)
				member := typeOracle.selectorMember(file, x.X, x.Sel.Name)
				if member.kind == initMemberMethod && member.decl != nil {
					out[index.ReceiverTypeName(member.decl.Func.Recv)+"."+x.Sel.Name] = true
				} else if member.kind == initMemberMethod {
					out[x.Sel.Name] = true
				} else if member.kind == initMemberUnknown && methods[x.Sel.Name] != nil && !out[x.Sel.Name] {
					out[x.Sel.Name] = false // a guess: the receiver's type is not known
				}
				return false
			case *ast.CompositeLit:
				walkTypeRefs(x.Type, file, out)
				keysAreValues := literalKeysAreValues(x.Type, 0)
				for _, elt := range x.Elts {
					kv, ok := elt.(*ast.KeyValueExpr)
					if !ok {
						walkRefs(elt, file, out)
						continue
					}
					walkRefs(kv.Value, file, out)
					if !keysAreValues {
						continue
					}
					if id, ok := kv.Key.(*ast.Ident); !ok || keysAreCertain(x.Type) {
						walkRefs(kv.Key, file, out)
					} else if refs := map[string]bool{}; true {
						// a field name, if the type is a struct
						walkRefs(id, file, refs)
						for n := range refs {
							if _, known := out[n]; !known {
								out[n] = false
							}
						}
					}
				}
				return false
			case *ast.CallExpr:
				fun := ast.Unparen(x.Fun)
				if id, ok := fun.(*ast.Ident); ok && (id.Name == "new" || id.Name == "make") {
					_, packageShadowed := ix.Lookup(id.Name)
					if !packageShadowed && !localAt(file, id.Name, id.Pos()) {
						if len(x.Args) > 1 {
							for _, arg := range x.Args[1:] {
								walkRefs(arg, file, out)
							}
						}
						return false
					}
				}
				if !typeExprName(fun, 0) {
					walkRefs(x.Fun, file, out)
				}
				for _, arg := range x.Args {
					walkRefs(arg, file, out)
				}
				return false
			case *ast.Ident:
				if localAt(file, x.Name, x.Pos()) {
					return true
				}
				if declared[x.Name] || ix.Funcs[x.Name] != nil || methods[x.Name] != nil {
					out[x.Name] = true
				}
			}
			return true
		})
	}
	refs := func(file *syntax.File, n ast.Node, out map[string]bool) {
		walkRefs(n, file, out)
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
		if d.Func != nil && d.Func.Body != nil {
			refs(d.File, d.Func.Body, r)
		}
		// follow function-valued references one level further
		for n, sure := range maps.Clone(r) {
			if declared[n] {
				continue
			}
			for m, ok := range funcRefs(n, depth+1) {
				r[m] = r[m] || sure && ok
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
			refs(d.File, e, names)
		}
		walkTypeRefs(vs.Type, d.File, names)
		walkTypeRefs(d.InheritedType, d.File, names)
		// widen direct references through function bodies
		for n, sure := range maps.Clone(names) {
			if declared[n] {
				continue
			}
			for m, ok := range funcRefs(n, 0) {
				names[m] = names[m] || sure && ok
			}
		}
		for n, sure := range names {
			if !declared[n] {
				continue
			}
			if dep := providedBy[n]; dep != nil && dep != vs {
				ds[dep] = ds[dep] || sure
			}
		}
		deps[vs] = ds
	}

	return sortInitSpecs(ix, reps, deps)
}

type initMemberKind int

const (
	initMemberUnknown initMemberKind = iota
	initMemberNone
	initMemberField
	initMemberMethod
)

type initMember struct {
	kind  initMemberKind
	typ   initTypeRef
	decl  *index.Decl
	depth int
}

// initTypeOracle answers small static-type questions for package
// initialization ordering. It is deliberately local and syntactic: an
// unknown shape stays unknown, so the dependency scan can fall back to
// its conservative approximation without mistaking one shape for another.
type initTypeOracle struct {
	ix           *index.Index
	scopeFor     func(*syntax.File) *syntax.LocalScopes
	typeExprName func(ast.Expr, int) bool
}

func newInitTypeOracle(ix *index.Index, scopeFor func(*syntax.File) *syntax.LocalScopes, typeExprName func(ast.Expr, int) bool) *initTypeOracle {
	return &initTypeOracle{ix: ix, scopeFor: scopeFor, typeExprName: typeExprName}
}

func (o *initTypeOracle) conversionType(e ast.Expr) ast.Expr {
	if x, ok := ast.Unparen(e).(*ast.CallExpr); ok {
		fun := ast.Unparen(x.Fun)
		if o.typeExprName(fun, 0) {
			return fun
		}
	}
	return nil
}

func (o *initTypeOracle) inferSimpleType(e ast.Expr) ast.Expr {
	switch x := ast.Unparen(e).(type) {
	case *ast.CompositeLit:
		return x.Type
	case *ast.UnaryExpr:
		if x.Op == token.AND {
			return o.inferSimpleType(x.X)
		}
	case *ast.CallExpr:
		return o.conversionType(x)
	}
	return nil
}

func (o *initTypeOracle) staticType(e ast.Expr, file *syntax.File) *initTypeRef {
	return o.staticTypeRef(initTypeRef{Expr: e, File: file})
}

func (o *initTypeOracle) staticTypeRef(ref initTypeRef) *initTypeRef {
	withExpr := func(e ast.Expr) *initTypeRef {
		if e == nil {
			return nil
		}
		out := ref
		out.Expr = e
		return &out
	}
	switch x := ast.Unparen(ref.Expr).(type) {
	case *ast.Ident:
		if sc := o.scopeFor(ref.File); sc != nil {
			if b, ok := sc.BindingAt(x.Name, x.Pos()); ok {
				if b.Type != nil {
					return withExpr(b.Type)
				}
				if b.Value != nil {
					return withExpr(o.inferSimpleType(b.Value))
				}
				return nil
			}
		}
		if o.ix.Types[x.Name] != nil {
			return withExpr(x)
		}
		if d := o.ix.Vars[x.Name]; d != nil {
			if vs, ok := d.Spec.(*ast.ValueSpec); ok {
				if vs.Type != nil {
					return &initTypeRef{Expr: vs.Type, File: d.File}
				}
				if len(vs.Values) == len(vs.Names) && d.NameIdx < len(vs.Values) {
					if te := o.inferSimpleType(vs.Values[d.NameIdx]); te != nil {
						return &initTypeRef{Expr: te, File: d.File}
					}
				}
			}
		}
	case *ast.CompositeLit:
		return withExpr(x.Type)
	case *ast.UnaryExpr:
		if x.Op == token.AND {
			return o.staticTypeRef(initTypeRef{Expr: x.X, File: ref.File, Env: ref.Env})
		}
	case *ast.StarExpr:
		return o.staticTypeRef(initTypeRef{Expr: x.X, File: ref.File, Env: ref.Env})
	case *ast.SelectorExpr:
		if bt := o.staticTypeRef(initTypeRef{Expr: x.X, File: ref.File, Env: ref.Env}); bt != nil {
			if m := o.memberRef(*bt, x.Sel.Name, 8, false); m.kind == initMemberField && m.typ.Expr != nil {
				out := m.typ
				return &out
			}
		}
	case *ast.CallExpr:
		return withExpr(o.conversionType(x))
	}
	return nil
}

func (o *initTypeOracle) typeSpecOf(file *syntax.File, id *ast.Ident) (*ast.TypeSpec, *syntax.File) {
	if sc := o.scopeFor(file); sc != nil {
		if b, ok := sc.BindingAt(id.Name, id.Pos()); ok {
			if b.TypeSpec == nil {
				return nil, nil
			}
			return b.TypeSpec, file
		}
	}
	td := o.ix.Types[id.Name]
	if td == nil || td.Decl == nil {
		return nil, nil
	}
	ts, _ := td.Decl.Spec.(*ast.TypeSpec)
	return ts, td.Decl.File
}

func (o *initTypeOracle) selectorMember(file *syntax.File, recv ast.Expr, sel string) initMember {
	bt := o.staticType(recv, file)
	if bt == nil {
		return initMember{kind: initMemberUnknown}
	}
	return o.memberRef(*bt, sel, 8, false)
}

func mergeInitMember(best, next initMember) initMember {
	if next.kind == initMemberUnknown || next.kind == initMemberNone {
		return best
	}
	if best.kind == initMemberUnknown || best.kind == initMemberNone || next.depth < best.depth {
		return next
	}
	if next.depth == best.depth {
		return initMember{kind: initMemberNone}
	}
	return best
}

// initTypeRef is a type expression together with the lexical context that
// gives its identifiers meaning. Generic type arguments are kept as these
// references instead of rewriting the declaration AST: copying a struct or
// function type would eagerly walk fields and signatures unrelated to the
// selector being resolved.
type initTypeRef struct {
	Expr ast.Expr
	File *syntax.File
	Env  initTypeEnv
}

type initTypeEnv map[string]initTypeRef

func (o *initTypeOracle) structMemberEnv(file *syntax.File, st *ast.StructType, sel string, depth int, env initTypeEnv) initMember {
	if st == nil || st.Fields == nil {
		return initMember{kind: initMemberNone}
	}
	for _, f := range st.Fields.List {
		for _, n := range f.Names {
			if n.Name == sel {
				return initMember{kind: initMemberField, typ: initTypeRef{Expr: f.Type, File: file, Env: env}}
			}
		}
	}
	best := initMember{kind: initMemberNone}
	for _, f := range st.Fields.List {
		if len(f.Names) != 0 {
			continue
		}
		// Embedded types are members of the struct shape: their own
		// declared methods promote even when this struct was reached
		// through a defined-type chain.
		m := o.memberEnv(file, f.Type, sel, depth-1, env, false)
		if m.kind == initMemberField || m.kind == initMemberMethod {
			m.depth++
			best = mergeInitMember(best, m)
		}
	}
	return best
}

func (o *initTypeOracle) instantiatedMember(file *syntax.File, x ast.Expr, args []ast.Expr, sel string, depth int, env initTypeEnv, skipDefinedMethods bool) initMember {
	id, ok := ast.Unparen(x).(*ast.Ident)
	if !ok {
		return initMember{kind: initMemberUnknown}
	}
	ts, tsfile := o.typeSpecOf(file, id)
	if ts == nil || ts.TypeParams == nil {
		return initMember{kind: initMemberUnknown}
	}
	names := syntax.TypeParamNames(ts.TypeParams)
	if len(names) == 0 || len(names) != len(args) {
		return initMember{kind: initMemberUnknown}
	}
	if !skipDefinedMethods {
		if td := o.ix.Types[id.Name]; td != nil {
			if md := td.Methods[sel]; md != nil {
				return initMember{kind: initMemberMethod, decl: md}
			}
		}
	}
	// Keep each argument in the instantiation site's context. In particular,
	// an argument written as the outer declaration's T remains that T until
	// the member walk reaches it through the inner declaration's binding.
	env2 := initTypeEnv{}
	for i, name := range names {
		env2[name] = initTypeRef{Expr: args[i], File: file, Env: env}
	}
	// A defined type does not inherit methods declared on the type in its
	// underlying chain; an alias keeps whatever the caller could see.
	skip := skipDefinedMethods || !ts.Assign.IsValid()
	return o.memberEnv(tsfile, ts.Type, sel, depth-1, env2, skip)
}

// memberEnv resolves sel on te just far enough to distinguish a field from
// a method. Depth zero members win over promotions; equal-depth ambiguous
// members are treated as absent because gc rejects that selector.
func (o *initTypeOracle) memberEnv(file *syntax.File, te ast.Expr, sel string, depth int, env initTypeEnv, skipDefinedMethods bool) initMember {
	return o.memberRef(initTypeRef{Expr: te, File: file, Env: env}, sel, depth, skipDefinedMethods)
}

func (o *initTypeOracle) memberRef(ref initTypeRef, sel string, depth int, skipDefinedMethods bool) initMember {
	if depth <= 0 || ref.Expr == nil {
		return initMember{kind: initMemberUnknown}
	}
	file := ref.File
	env := ref.Env
	switch x := ast.Unparen(ref.Expr).(type) {
	case *ast.StarExpr:
		return o.memberRef(initTypeRef{Expr: x.X, File: file, Env: env}, sel, depth-1, skipDefinedMethods)
	case *ast.IndexExpr:
		if m := o.instantiatedMember(file, x.X, []ast.Expr{x.Index}, sel, depth, env, skipDefinedMethods); m.kind != initMemberUnknown {
			return m
		}
		return o.memberRef(initTypeRef{Expr: x.X, File: file, Env: env}, sel, depth-1, skipDefinedMethods)
	case *ast.IndexListExpr:
		if m := o.instantiatedMember(file, x.X, x.Indices, sel, depth, env, skipDefinedMethods); m.kind != initMemberUnknown {
			return m
		}
		return o.memberRef(initTypeRef{Expr: x.X, File: file, Env: env}, sel, depth-1, skipDefinedMethods)
	case *ast.SelectorExpr:
		// a type of another package has no method that this one declares
		return initMember{kind: initMemberNone}
	case *ast.StructType:
		return o.structMemberEnv(file, x, sel, depth-1, env)
	case *ast.InterfaceType:
		if x.Methods != nil {
			for _, f := range x.Methods.List {
				for _, n := range f.Names {
					if n.Name == sel {
						return initMember{kind: initMemberNone}
					}
				}
			}
		}
		return initMember{kind: initMemberNone}
	case *ast.Ident:
		if r, ok := env[x.Name]; ok {
			// A type-parameter binding is substitution bookkeeping, not a
			// promoted member or another type declaration. Following it must
			// not consume the bounded member-search depth.
			return o.memberRef(r, sel, depth, skipDefinedMethods)
		}
		ts, tsfile := o.typeSpecOf(file, x)
		if ts == nil {
			return initMember{kind: initMemberUnknown}
		}
		if !skipDefinedMethods {
			if td := o.ix.Types[x.Name]; td != nil {
				if md := td.Methods[sel]; md != nil {
					return initMember{kind: initMemberMethod, decl: md}
				}
			}
		}
		// Another type declaration starts a fresh type-parameter scope. Its
		// own parameters are bound only when the type was explicitly
		// instantiated (see instantiatedMember).
		next := initTypeRef{Expr: ts.Type, File: tsfile}
		if ts.Assign.IsValid() {
			return o.memberRef(next, sel, depth-1, skipDefinedMethods)
		}
		if st, ok := ast.Unparen(ts.Type).(*ast.StructType); ok {
			return o.structMemberEnv(tsfile, st, sel, depth-1, nil)
		}
		if it, ok := ast.Unparen(ts.Type).(*ast.InterfaceType); ok {
			return o.memberRef(initTypeRef{Expr: it, File: tsfile}, sel, depth-1, skipDefinedMethods)
		}
		// A defined type does not inherit methods declared on the type
		// in its underlying chain, but the underlying struct shape still
		// promotes members of that shape's own embedded fields.
		return o.memberRef(next, sel, depth-1, true)
	}
	return initMember{kind: initMemberUnknown}
}

// specQueue is a heap of the specs still to be emitted. A spec whose
// priority rises is queued again, so its older entries come out later.
type specQueue []queuedSpec

type queuedSpec struct {
	spec *ast.ValueSpec
	prio [4]int // const rank, kind of what blocks it, outstanding dependencies, declaration order
}

func (q specQueue) Len() int           { return len(q) }
func (q specQueue) Less(i, j int) bool { return slices.Compare(q[i].prio[:], q[j].prio[:]) < 0 }
func (q specQueue) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *specQueue) Push(x any)        { *q = append(*q, x.(queuedSpec)) }
func (q *specQueue) Pop() any {
	old := *q
	last := old[len(old)-1]
	*q = old[:len(old)-1]
	return last
}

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
	nsure := map[*ast.ValueSpec]int{} // those of ndeps that are not guesses
	consumers := map[*ast.ValueSpec][]*ast.ValueSpec{}
	for _, d := range reps {
		vs := d.Spec.(*ast.ValueSpec)
		ndeps[vs] = len(deps[vs])
		for dep, sure := range deps[vs] {
			if sure {
				nsure[vs]++
			}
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
	ready := make(specQueue, 0, len(reps))
	push := func(vs *ast.ValueSpec) {
		rank := 1
		if ndeps[vs] == 0 && isConstSpec(vs) {
			rank = 0
		}
		// a guess may close a cycle that the program does not have
		blocked := min(nsure[vs], 1)
		if ndeps[vs] > 0 {
			blocked++
		}
		heap.Push(&ready, queuedSpec{vs, [4]int{rank, blocked, ndeps[vs], order[vs]}})
	}
	for _, d := range reps {
		push(d.Spec.(*ast.ValueSpec))
	}
	for len(emitted) < len(bySpec) {
		next := heap.Pop(&ready).(queuedSpec)
		if emitted[next.spec] {
			continue // queued again when a dependency was emitted
		}
		best := bySpec[next.spec]
		// a dependency cycle leaves every node dep-blocked; the minimum
		// still pops, keeping the order total like go's cycle fallback.
		vs := best.Spec.(*ast.ValueSpec)
		emitted[vs] = true
		out = append(out, best)
		for _, consumer := range consumers[vs] {
			ndeps[consumer]--
			if deps[consumer][vs] {
				nsure[consumer]--
			}
			if !emitted[consumer] {
				push(consumer)
			}
		}
	}
	return out
}
