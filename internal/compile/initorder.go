package compile

import (
	"go/ast"
	"go/token"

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
			case *ast.SelectorExpr:
				walkRefs(x.X, file, out)
				member := typeOracle.selectorMember(file, x.X, x.Sel.Name)
				if member.kind == initMemberMethod && member.decl != nil {
					out[index.ReceiverTypeName(member.decl.Func.Recv)+"."+x.Sel.Name] = true
				} else if member.kind == initMemberMethod || (member.kind == initMemberUnknown && methods[x.Sel.Name] != nil) {
					out[x.Sel.Name] = true
				}
				return false
			case *ast.CompositeLit:
				walkTypeRefs(x.Type, file, out)
				keysAreValues := literalKeysAreValues(x.Type, 0)
				for _, elt := range x.Elts {
					if kv, ok := elt.(*ast.KeyValueExpr); ok && !keysAreValues {
						walkRefs(kv.Value, file, out)
					} else {
						walkRefs(elt, file, out)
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
			refs(d.File, e, names)
		}
		walkTypeRefs(vs.Type, d.File, names)
		walkTypeRefs(d.InheritedType, d.File, names)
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
