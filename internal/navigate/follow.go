package navigate

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"sort"
	"strings"

	"github.com/podhmo/minigo/syntax"
)

// follow.go traces the type of an expression through declarations,
// without go/types: a variable to its declared type or initializer, a
// call to the result type of the function, and so on, reading packages
// as it reaches them. It answers "unknown" rather than guess, and it
// assumes the code compiles.

// typ is a type expression with the context its names resolve in.
type typ struct {
	expr ast.Expr
	file *file
	args map[string]typ // type arguments for the type parameters expr mentions
}

// maxFollow bounds a chain of declarations: only invalid code is cyclic.
const maxFollow = 50

func builtinType(f *file, name string) typ {
	return typ{expr: &ast.Ident{Name: name}, file: f}
}

// localScopes returns the local bindings of the top-level declaration
// around pos: no binding outlives its declaration, and most of a file is
// never asked about.
func (f *file) localScopes(pos token.Pos) *syntax.LocalScopes {
	i := sort.Search(len(f.ast.Decls), func(i int) bool { return pos < f.ast.Decls[i].End() })
	if i == len(f.ast.Decls) || pos < f.ast.Decls[i].Pos() {
		return &syntax.LocalScopes{}
	}
	decl := f.ast.Decls[i]
	s := f.scopes[decl]
	if s == nil {
		if f.scopes == nil {
			f.scopes = map[ast.Decl]*syntax.LocalScopes{}
		}
		s = declScopes(decl)
		f.scopes[decl] = s
	}
	return s
}

func declScopes(decl ast.Decl) *syntax.LocalScopes {
	return syntax.NewLocalScopes(&ast.File{Name: &ast.Ident{Name: "_"}, Decls: []ast.Decl{decl}})
}

// index returns p's top-level declarations by name.
func (n *Navigator) index(p *pkg) map[string]*Decl {
	if p.top == nil {
		p.top, p.owned = map[string]*Decl{}, map[string]map[string]*Decl{}
		for _, d := range n.all(p) {
			if d.owner == "" {
				p.top[d.name] = d
				continue
			}
			if p.owned[d.owner] == nil {
				p.owned[d.owner] = map[string]*Decl{}
			}
			p.owned[d.owner][d.name] = d
		}
	}
	return p.top
}

// imported loads the package an import path names, without its external
// tests, or returns nil when it cannot be found.
func (n *Navigator) imported(path string) *pkg {
	was := n.following
	n.following = true
	defer func() { n.following = was }()
	dir := n.dirOf(path)
	if dir == "" {
		return nil
	}
	ps, err := n.load(dir, path)
	if err != nil || len(ps) == 0 {
		return nil
	}
	return ps[0]
}

// dirOf returns the directory of an import path, or "" when it cannot be
// found.
func (n *Navigator) dirOf(path string) string {
	dir, ok := n.located[path]
	if !ok {
		dir, _ = n.loc.FindPackageDir(path)
		n.located[path] = dir
	}
	return dir
}

// importOf returns the path f imports under name. The name of an import
// without an alias is the package clause of what it imports, which only
// has to be read when no import path ends in name.
func (n *Navigator) importOf(f *file, name string) (string, bool) {
	if path, ok := f.imports[name]; ok {
		return path, path != ""
	}
	if f.imports == nil {
		f.imports = map[string]string{}
	}
	find := func(match func(*syntax.Import) bool) bool {
		for _, spec := range f.ast.Imports {
			imp := &syntax.Import{Path: n.importedPath(f, spec)}
			if spec.Name != nil {
				imp.Alias = spec.Name.Name
			}
			if match(imp) {
				f.imports[name] = imp.Path
				return true
			}
		}
		return false
	}
	if !find(func(i *syntax.Import) bool { return i.Alias == name }) &&
		!find(func(i *syntax.Import) bool {
			if i.Alias != "" || i.LocalName() != name {
				return false
			}
			got := n.packageName(i.Path)
			return got == "" || got == name
		}) &&
		!find(func(i *syntax.Import) bool {
			return i.Alias == "" && n.packageName(i.Path) == name
		}) {
		f.imports[name] = ""
	}
	return f.imports[name], f.imports[name] != ""
}

// importedPath returns the import path spec stands for in f. The standard
// library uses its own copies of some modules, which go list names
// vendor/path: they are not the packages the current module imports.
func (n *Navigator) importedPath(f *file, spec *ast.ImportSpec) string {
	path := strings.Trim(spec.Path.Value, "\"`")
	src := filepath.Join(n.ctx.GOROOT, "src")
	if rel, err := filepath.Rel(src, filepath.Dir(f.name)); err != nil || !filepath.IsLocal(rel) {
		return path
	}
	dir, err := n.loc.FindPackageDirFrom(filepath.Dir(f.name), path)
	if err != nil {
		return path
	}
	if rel, err := filepath.Rel(src, dir); err == nil && strings.Contains("/"+filepath.ToSlash(rel), "/vendor/") {
		return filepath.ToSlash(rel)
	}
	return path
}

// topLevel resolves an unqualified name that is not local to f: a
// declaration of its package or of a dot import. It returns nil for a
// predeclared or unknown name.
func (n *Navigator) topLevel(f *file, name string) *Decl {
	if d := n.index(f.pkg)[name]; d != nil {
		return d
	}
	for _, spec := range f.ast.Imports {
		if spec.Name != nil && spec.Name.Name == "." && ast.IsExported(name) {
			if p := n.imported(n.importedPath(f, spec)); p != nil {
				if d := n.index(p)[name]; d != nil {
					return d
				}
			}
		}
	}
	return nil
}

// qualified resolves pkg.Name. ok is false when x does not have that form;
// d is nil when the package or the name was not found in it.
func (n *Navigator) qualified(f *file, x *ast.SelectorExpr) (path string, d *Decl, ok bool) {
	if path, ok = n.packageOf(f, x); !ok {
		return "", nil, false
	}
	if p := n.imported(path); p != nil {
		d = n.index(p)[x.Sel.Name]
	}
	return path, d, true
}

// packageOf returns the import path of pkg in pkg.Name, without loading it.
func (n *Navigator) packageOf(f *file, x *ast.SelectorExpr) (path string, ok bool) {
	id, isIdent := x.X.(*ast.Ident)
	if !isIdent || f.localScopes(id.Pos()).At(id.Name, id.Pos()) {
		return "", false
	}
	if path, ok = n.importOf(f, id.Name); !ok {
		return "", false
	}
	// No package declares a name that one of its files imports. But the
	// name of an import that cannot be read is a guess.
	if n.packageName(path) == "" && n.index(f.pkg)[id.Name] != nil {
		return "", false
	}
	return path, true
}

// strip removes parentheses and pointers and replaces names that stand
// for another type: type arguments, constraints of type parameters, and
// aliases. decl is the defined type t names, nil when t is a composite, a
// builtin or a local type. ok is false when a name could not be resolved.
func (n *Navigator) strip(t typ) (_ typ, decl *Decl, ok bool) { return n.resolve(t, false) }

// resolve is strip, except that with exact set it stops at a pointer and
// at a type parameter, which are then the type itself.
func (n *Navigator) resolve(t typ, exact bool) (_ typ, decl *Decl, ok bool) {
	for range maxFollow {
		switch x := t.expr.(type) {
		case *ast.ParenExpr:
			t.expr = x.X
		case *ast.StarExpr:
			if exact {
				return t, nil, true
			}
			t.expr = x.X
		case *ast.IndexExpr:
			g, d, done := n.instance(t, x.X, []ast.Expr{x.Index})
			if done {
				return g, d, d != nil
			}
			t = g
		case *ast.IndexListExpr:
			g, d, done := n.instance(t, x.X, x.Indices)
			if done {
				return g, d, d != nil
			}
			t = g
		case *ast.Ident:
			if arg, ok := t.args[x.Name]; ok {
				t = arg
				continue
			}
			if b, ok := t.file.localScopes(x.Pos()).BindingAt(x.Name, x.Pos()); ok && x.Pos().IsValid() {
				switch {
				case b.TypeSpec != nil:
					t.expr = b.TypeSpec.Type
				case b.TypeParam:
					if exact {
						return t, nil, true
					}
					c := n.constraint(t.file, x)
					if c == nil {
						return t, nil, false
					}
					t.expr = c
				default:
					return t, nil, false
				}
				continue
			}
			d := n.topLevel(t.file, x.Name)
			if d == nil {
				return t, nil, true // predeclared
			}
			var done bool
			if t, done = aliasTarget(t, d); done {
				return t, d, d.Kind == "type"
			}
		case *ast.SelectorExpr:
			_, d, _ := n.qualified(t.file, x)
			if d == nil {
				return t, nil, false
			}
			var done bool
			if t, done = aliasTarget(t, d); done {
				return t, d, d.Kind == "type"
			}
		case nil:
			return t, nil, false
		default:
			return t, nil, true
		}
	}
	return t, nil, false
}

// aliasTarget replaces an alias by what it stands for. done is true when d
// is no alias.
func aliasTarget(t typ, d *Decl) (_ typ, done bool) {
	if spec, ok := d.node.(*ast.TypeSpec); ok && spec.Assign.IsValid() {
		return typ{expr: spec.Type, file: d.file}, false
	}
	return t, true
}

// instance resolves the generic type base names and binds its type
// parameters. done is false for an alias, which leaves the type it stands
// for to strip; d is nil when base is unknown.
func (n *Navigator) instance(t typ, base ast.Expr, args []ast.Expr) (_ typ, d *Decl, done bool) {
	switch x := ast.Unparen(base).(type) {
	case *ast.Ident:
		d = n.topLevel(t.file, x.Name)
	case *ast.SelectorExpr:
		_, d, _ = n.qualified(t.file, x)
	}
	if d == nil || d.Kind != "type" {
		return t, nil, true
	}
	bound := map[string]typ{}
	for i, name := range syntax.TypeParamNames(d.node.(*ast.TypeSpec).TypeParams) {
		if i < len(args) {
			bound[name] = typ{expr: args[i], file: t.file, args: t.args}
		}
	}
	t, done = aliasTarget(typ{expr: base, file: t.file}, d)
	t.args = bound
	return t, d, done
}

// constraint returns the constraint of the type parameter id names, or
// nil when the enclosing declaration does not tell.
func (n *Navigator) constraint(f *file, id *ast.Ident) ast.Expr {
	of := func(fl *ast.FieldList, name string) ast.Expr {
		if fl == nil {
			return nil
		}
		for _, field := range fl.List {
			for _, x := range field.Names {
				if x.Name == name {
					return field.Type
				}
			}
		}
		return nil
	}
	for _, decl := range f.ast.Decls {
		if id.Pos() < decl.Pos() || id.Pos() >= decl.End() {
			continue
		}
		switch x := decl.(type) {
		case *ast.FuncDecl:
			if c := of(x.Type.TypeParams, id.Name); c != nil {
				return c
			}
			if x.Recv == nil || len(x.Recv.List) == 0 {
				return nil
			}
			// A receiver renames the parameters of its type. The constraint
			// is only usable here when the type is declared in this file.
			t := n.index(f.pkg)[syntax.AnonFieldName(x.Recv.List[0].Type)]
			if t == nil || t.Kind != "type" || t.file != f {
				return nil
			}
			params := t.node.(*ast.TypeSpec).TypeParams
			names := syntax.TypeParamNames(params)
			for i, name := range syntax.RecvTypeParamNames(x.Recv) {
				if name == id.Name && i < len(names) {
					return of(params, names[i])
				}
			}
		case *ast.GenDecl:
			for _, spec := range x.Specs {
				if ts, ok := spec.(*ast.TypeSpec); ok && id.Pos() < ts.End() && id.Pos() >= ts.Pos() {
					return of(ts.TypeParams, id.Name)
				}
			}
		}
	}
	return nil
}

// underlying follows defined types to a composite or a builtin.
func (n *Navigator) underlying(t typ) (typ, bool) { return n.underlyingOf(t, false) }

// underlyingOf is underlying with the exact of resolve.
func (n *Navigator) underlyingOf(t typ, exact bool) (typ, bool) {
	for range maxFollow {
		s, d, ok := n.resolve(t, exact)
		if !ok || d == nil {
			return s, ok
		}
		t = typ{expr: d.node.(*ast.TypeSpec).Type, file: d.file, args: s.args}
	}
	return t, false
}

// found is the result of a member lookup.
type found int

const (
	memberUnknown found = iota // some type on the way is unknown
	memberAbsent               // the type is known and has no such member
	memberFound
)

// errorMethod is the signature of the predeclared error's Error.
var errorMethod = &ast.FuncType{
	Params:  &ast.FieldList{},
	Results: &ast.FieldList{List: []*ast.Field{{Type: ast.NewIdent("string")}}},
}

// member is a field or method found by [Navigator.member].
type member struct {
	owner *Decl // the defined type that declares it, nil for an unnamed struct or interface
	typ   typ
	fn    *ast.FuncDecl // the method's declaration, nil for a field or an interface's method
	iface *typ          // the interface whose method it is, as embedded in or named by the operand
	ptr   bool          // only *T has the method, not T
}

// member finds the field or method name of t, promoted ones included, by
// depth as Go does. A name that two types at the same depth offer is absent.
func (n *Navigator) member(t typ, name string) (m member, res found) {
	type step struct {
		typ
		iface   *typ
		pointer bool // reached through an embedded pointer
	}
	level, res := []step{{typ: t}}, memberAbsent
	seen := map[ast.Node]int{}
	type embedding struct {
		iface *typ
		node  ast.Node
	}
	embedded := map[embedding]bool{}
	for depth := 1; len(level) > 0; depth++ {
		var next []step
		var hits []member
		for i := 0; i < len(level); i++ { // grows by embedded interfaces
			at := level[i]
			s, d, ok := n.strip(at.typ)
			if !ok {
				res = memberUnknown
				continue
			}
			node := ast.Node(s.expr) // of a local or unnamed type
			if d != nil {
				node = d.node
			}
			if seen[node] != 0 && seen[node] < depth {
				continue
			}
			seen[node] = depth
			if at.iface != nil {
				if embedded[embedding{at.iface, node}] {
					continue
				}
				embedded[embedding{at.iface, node}] = true
			}
			if d != nil {
				if m := d.pkg.owned[d.name][name]; m != nil {
					fn := m.node.(*ast.FuncDecl)
					_, star := ast.Unparen(fn.Recv.List[0].Type).(*ast.StarExpr)
					hits = append(hits, member{
						owner: d, fn: fn, ptr: star && !at.pointer,
						typ: typ{expr: fn.Type, file: m.file, args: receiverArgs(d, fn, s.args)},
					})
					continue
				}
			}
			u, ok := n.underlying(s)
			if !ok {
				res = memberUnknown
				continue
			}
			var fl *ast.FieldList
			iface := at.iface
			switch x := u.expr.(type) {
			case *ast.StructType:
				fl = x.Fields
			case *ast.InterfaceType:
				fl = x.Methods
				if iface == nil {
					iface = &s
				}
			case *ast.Ident:
				if x.Name == "error" && name == "Error" {
					if iface == nil {
						iface = &s
					}
					hits = append(hits, member{typ: typ{expr: errorMethod, file: u.file}, iface: iface})
				}
			}
			if fl == nil {
				continue
			}
			for _, f := range fl.List {
				ft := typ{expr: f.Type, file: u.file, args: u.args}
				hit := func() { hits = append(hits, member{owner: declaring(d, u), typ: ft, iface: iface}) }
				if len(f.Names) == 0 {
					if iface == nil && syntax.AnonFieldName(f.Type) == name {
						hit()
						continue
					}
					if iface != nil {
						// All methods of an interface are at its own depth.
						level = append(level, step{ft, iface, at.pointer})
						continue
					}
					t, _, _ := n.resolve(ft, true)
					next = append(next, step{ft, nil, at.pointer || isPointer(t)})
				}
				for _, id := range f.Names {
					if id.Name == name {
						hit()
					}
				}
			}
		}
		if len(hits) > 0 {
			for _, h := range hits[1:] {
				// Interfaces embedded in one interface may repeat a method.
				if h.iface == nil || h.iface != hits[0].iface {
					return member{}, memberAbsent
				}
			}
			return hits[0], memberFound
		}
		level = next
	}
	return member{}, res
}

// declaring returns the type whose declaration writes out the member list
// u: d itself, or the type d is defined as (type A B shares B's fields).
func declaring(d *Decl, u typ) *Decl {
	if d == nil || d.node.(*ast.TypeSpec).Type == u.expr {
		return d
	}
	for _, t := range u.file.pkg.top {
		if spec, ok := t.node.(*ast.TypeSpec); ok && spec.Type == u.expr {
			return t
		}
	}
	return nil
}

// receiverArgs renames type arguments from the parameters of the type
// declaration to those of the method's receiver.
func receiverArgs(d *Decl, fn *ast.FuncDecl, args map[string]typ) map[string]typ {
	if len(args) == 0 {
		return nil
	}
	out := map[string]typ{}
	names := syntax.TypeParamNames(d.node.(*ast.TypeSpec).TypeParams)
	for i, name := range syntax.RecvTypeParamNames(fn.Recv) {
		if i < len(names) {
			if a, ok := args[names[i]]; ok {
				out[name] = a
			}
		}
	}
	return out
}

// typeOf returns the type of e in f. For a call with several results,
// index picks one; elsewhere it is 0. Pointers are not told apart from
// what they point to.
func (n *Navigator) typeOf(e ast.Expr, f *file, index int) (typ, bool) {
	return n.typeOfDepth(e, f, index, maxFollow)
}

func (n *Navigator) typeOfDepth(e ast.Expr, f *file, index, depth int) (typ, bool) {
	if depth--; depth < 0 {
		return typ{}, false
	}
	of := func(e ast.Expr, index int) (typ, bool) { return n.typeOfDepth(e, f, index, depth) }
	is := func(e ast.Expr) (typ, bool) { return typ{expr: e, file: f}, e != nil }
	switch x := e.(type) {
	case *ast.ParenExpr:
		return of(x.X, index)
	case *ast.StarExpr:
		return of(x.X, 0)
	case *ast.UnaryExpr:
		t, ok := of(x.X, 0)
		if ok && x.Op == token.ARROW {
			return n.element(t, 1)
		}
		return t, ok
	case *ast.BinaryExpr:
		switch x.Op {
		case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ, token.LAND, token.LOR:
			return builtinType(f, "bool"), true
		case token.SHL, token.SHR:
			return of(x.X, 0)
		}
		if _, ok := ast.Unparen(x.X).(*ast.BasicLit); ok { // 2 * time.Second
			return of(x.Y, 0)
		}
		return of(x.X, 0)
	case *ast.BasicLit:
		switch x.Kind {
		case token.STRING:
			return builtinType(f, "string"), true
		case token.CHAR:
			return builtinType(f, "rune"), true
		case token.INT:
			return builtinType(f, "int"), true
		}
		return builtinType(f, "float64"), true
	case *ast.CompositeLit:
		return is(x.Type)
	case *ast.FuncLit:
		return is(x.Type)
	case *ast.TypeAssertExpr:
		if x.Type == nil { // the guard of a type switch
			return of(x.X, 0)
		}
		return is(x.Type)
	case *ast.SliceExpr:
		return of(x.X, 0)
	case *ast.IndexExpr:
		if n.isType(x.X, f) {
			return is(x)
		}
		t, ok := of(x.X, 0)
		if !ok {
			return typ{}, false
		}
		if inst, ok := instantiate(t, []ast.Expr{x.Index}, f); ok {
			return inst, true
		}
		return n.element(t, 1)
	case *ast.IndexListExpr:
		if n.isType(x.X, f) {
			return is(x)
		}
		t, ok := of(x.X, 0)
		if !ok {
			return typ{}, false
		}
		return instantiate(t, x.Indices, f)
	case *ast.Ident:
		if b, ok := f.localScopes(x.Pos()).BindingAt(x.Name, x.Pos()); ok {
			switch {
			case b.TypeSpec != nil || b.TypeParam:
				return is(x)
			case b.Type != nil:
				if v, ok := b.Type.(*ast.Ellipsis); ok {
					return is(&ast.ArrayType{Elt: v.Elt})
				}
				return is(b.Type)
			case b.Value != nil:
				return of(b.Value, 0)
			case b.Tuple != nil:
				if _, call := ast.Unparen(b.Tuple).(*ast.CallExpr); !call && b.Index == 1 {
					return builtinType(f, "bool"), true // v, ok := m[k], x.(T) or <-ch
				}
				return of(b.Tuple, b.Index)
			case b.Range != nil:
				if t, ok := of(b.Range, 0); ok {
					return n.element(t, b.Index)
				}
			}
			return typ{}, false
		}
		if d := n.topLevel(f, x.Name); d != nil {
			return n.declType(d, depth)
		}
		return typ{}, false
	case *ast.SelectorExpr:
		if _, d, ok := n.qualified(f, x); ok {
			if d == nil {
				return typ{}, false
			}
			return n.declType(d, depth)
		}
		t, ok := of(x.X, 0)
		if !ok {
			return typ{}, false
		}
		m, res := n.member(t, x.Sel.Name)
		return m.typ, res == memberFound
	case *ast.CallExpr:
		return n.callType(x, f, index, depth)
	case *ast.ArrayType, *ast.MapType, *ast.ChanType, *ast.FuncType, *ast.StructType, *ast.InterfaceType:
		return is(x)
	}
	return typ{}, false
}

// declType is the type of a top-level name used as an expression. For a
// type it is the type itself, as in a method expression or conversion.
func (n *Navigator) declType(d *Decl, depth int) (typ, bool) {
	switch x := d.node.(type) {
	case *ast.FuncDecl:
		return typ{expr: x.Type, file: d.file}, true
	case *ast.TypeSpec:
		return typ{expr: x.Name, file: d.file}, true
	case *ast.ValueSpec:
		if x.Type != nil {
			return typ{expr: x.Type, file: d.file}, true
		}
		if len(x.Values) == 0 { // a const repeating the spec above it
			var above *ast.ValueSpec
			for _, spec := range d.group.Specs {
				if spec == ast.Spec(x) {
					break
				}
				if v, ok := spec.(*ast.ValueSpec); ok && (v.Type != nil || len(v.Values) > 0) {
					above = v
				}
			}
			if above == nil {
				return typ{}, false
			}
			x = above
			if x.Type != nil {
				return typ{expr: x.Type, file: d.file}, true
			}
		}
		if d.index < len(x.Values) {
			return n.typeOfDepth(x.Values[d.index], d.file, 0, depth)
		}
		return n.typeOfDepth(x.Values[0], d.file, d.index, depth)
	}
	return typ{}, false
}

func (n *Navigator) callType(call *ast.CallExpr, f *file, index, depth int) (typ, bool) {
	fun := ast.Unparen(call.Fun)
	if id, ok := fun.(*ast.Ident); ok && !f.localScopes(id.Pos()).At(id.Name, id.Pos()) && n.topLevel(f, id.Name) == nil {
		switch id.Name {
		case "new", "make":
			if len(call.Args) == 0 {
				return typ{}, false
			}
			if n.isType(call.Args[0], f) {
				return typ{expr: call.Args[0], file: f}, true
			}
			return n.typeOfDepth(call.Args[0], f, 0, depth) // new(expr)
		case "append", "min", "max":
			if len(call.Args) == 0 {
				return typ{}, false
			}
			return n.typeOfDepth(call.Args[0], f, 0, depth)
		case "len", "cap", "copy":
			return builtinType(f, "int"), true
		}
		// A conversion; anything else is a builtin without a useful result,
		// or a name whose declaration was not read.
		return builtinType(f, id.Name), syntax.IsPredeclaredType(id.Name)
	}
	if n.isType(fun, f) {
		return typ{expr: fun, file: f}, true
	}
	t, ok := n.typeOfDepth(fun, f, 0, depth)
	if !ok {
		return typ{}, false
	}
	u, ok := n.underlying(t)
	ft, isFunc := u.expr.(*ast.FuncType)
	if !ok || !isFunc || ft.Results == nil {
		return typ{}, false
	}
	args := u.args
	if ft.TypeParams != nil {
		args = n.inferArgs(call, u, f, depth)
	}
	i := 0
	for _, r := range ft.Results.List {
		if i += max(1, len(r.Names)); index < i {
			return typ{expr: r.Type, file: u.file, args: args}, true
		}
	}
	return typ{}, false
}

func hasArg(args map[string]typ, name string) bool {
	_, ok := args[name]
	return ok
}

// inferArgs matches the arguments of a call in f against the parameters of
// the generic function fn, keeping the type arguments already given. A
// type parameter it cannot infer gets an unknown type: left out, it would
// read as its constraint.
func (n *Navigator) inferArgs(call *ast.CallExpr, fn typ, f *file, depth int) map[string]typ {
	ft := fn.expr.(*ast.FuncType)
	args := map[string]typ{}
	for k, v := range fn.args {
		args[k] = v
	}
	params := map[string]bool{}
	for _, name := range syntax.TypeParamNames(ft.TypeParams) {
		params[name] = true
	}
	var match func(param ast.Expr, t typ)
	match = func(param ast.Expr, t typ) {
		switch p := param.(type) {
		case *ast.Ident:
			if params[p.Name] && !hasArg(args, p.Name) {
				args[p.Name] = t
			}
		case *ast.StarExpr:
			match(p.X, t)
		case *ast.Ellipsis:
			match(p.Elt, t)
		case *ast.UnaryExpr: // ~T in a constraint
			match(p.X, t)
		case *ast.IndexExpr, *ast.IndexListExpr:
			want, d, ok := n.strip(typ{expr: p, file: fn.file})
			got, of, known := n.strip(t)
			if !ok || !known || d == nil || d != of {
				return
			}
			for name, arg := range want.args {
				if a, ok := got.args[name]; ok {
					match(arg.expr, a)
				}
			}
		case *ast.ArrayType:
			if e, ok := n.element(t, 1); ok {
				match(p.Elt, e)
			}
		case *ast.ChanType:
			if e, ok := n.element(t, 1); ok {
				match(p.Value, e)
			}
		case *ast.MapType:
			if e, ok := n.element(t, 0); ok {
				match(p.Key, e)
			}
			if e, ok := n.element(t, 1); ok {
				match(p.Value, e)
			}
		case *ast.FuncType:
			u, ok := n.underlying(t)
			got, isFunc := u.expr.(*ast.FuncType)
			if !ok || !isFunc {
				return
			}
			pr, gr := syntax.FieldTypes(p.Results), syntax.FieldTypes(got.Results)
			for i := range min(len(pr), len(gr)) {
				match(pr[i], typ{expr: gr[i], file: u.file, args: u.args})
			}
		}
	}
	types := syntax.FieldTypes(ft.Params)
	for i, arg := range call.Args {
		if len(types) == 0 {
			break
		}
		if t, ok := n.typeOfDepth(arg, f, 0, depth); ok {
			match(types[min(i, len(types)-1)], t)
		}
	}
	// S ~[]E gives E once S is known.
	for _, field := range ft.TypeParams.List {
		for _, id := range field.Names {
			if a, ok := args[id.Name]; ok {
				match(field.Type, a)
			}
		}
	}
	for name := range params {
		if !hasArg(args, name) {
			args[name] = typ{}
		}
	}
	return args
}

// instantiate binds explicit type arguments of a generic function.
func instantiate(t typ, args []ast.Expr, f *file) (typ, bool) {
	ft, ok := t.expr.(*ast.FuncType)
	if !ok || ft.TypeParams == nil {
		return typ{}, false
	}
	out := typ{expr: ft, file: t.file, args: map[string]typ{}}
	for i, name := range syntax.TypeParamNames(ft.TypeParams) {
		if i < len(args) {
			out.args[name] = typ{expr: args[i], file: f}
		}
	}
	return out, true
}

// isType reports whether e names or spells a type.
func (n *Navigator) isType(e ast.Expr, f *file) bool {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return n.isType(x.X, f)
	case *ast.StarExpr:
		return n.isType(x.X, f)
	case *ast.IndexExpr:
		return n.isType(x.X, f)
	case *ast.IndexListExpr:
		return n.isType(x.X, f)
	case *ast.ArrayType, *ast.MapType, *ast.ChanType, *ast.FuncType, *ast.StructType, *ast.InterfaceType:
		return true
	case *ast.Ident:
		if b, ok := f.localScopes(x.Pos()).BindingAt(x.Name, x.Pos()); ok {
			return b.TypeSpec != nil || b.TypeParam
		}
		if d := n.topLevel(f, x.Name); d != nil {
			return d.Kind == "type"
		}
		return syntax.IsPredeclaredType(x.Name)
	case *ast.SelectorExpr:
		_, d, _ := n.qualified(f, x)
		return d != nil && d.Kind == "type"
	}
	return false
}

// element is what ranging over t yields: index 0 is the key, 1 the value.
// For a channel both are the element.
func (n *Navigator) element(t typ, index int) (typ, bool) {
	u, ok := n.underlying(t)
	if !ok {
		return typ{}, false
	}
	in := func(e ast.Expr) (typ, bool) { return typ{expr: e, file: u.file, args: u.args}, true }
	switch x := u.expr.(type) {
	case *ast.ArrayType:
		if index == 0 {
			return builtinType(u.file, "int"), true
		}
		return in(x.Elt)
	case *ast.MapType:
		if index == 0 {
			return in(x.Key)
		}
		return in(x.Value)
	case *ast.ChanType:
		return in(x.Value)
	case *ast.Ident:
		if x.Name == "string" && index == 1 {
			return builtinType(u.file, "rune"), true
		}
		return builtinType(u.file, "int"), true
	case *ast.FuncType: // an iterator: func(yield func(K, V) bool)
		if ps := syntax.FieldTypes(x.Params); len(ps) == 1 {
			if yield, ok := ps[0].(*ast.FuncType); ok {
				if vs := syntax.FieldTypes(yield.Params); index < len(vs) {
					return in(vs[index])
				}
			}
		}
	}
	return typ{}, false
}
