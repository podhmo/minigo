package navigate

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/token"
	"slices"
	"strings"

	"github.com/podhmo/minigo/syntax"
)

// Ref is one place that mentions a symbol.
type Ref struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
	In     string `json:"in,omitempty"` // the enclosing declaration, a symbol for def
	Test   bool   `json:"test,omitempty"`
	Text   string `json:"text"` // the source line, trimmed

	// Interface is set for a call through an interface: its symbol, or its
	// source when it has no name.
	Interface string `json:"interface,omitempty"`
	// Reason tells why the place could not be decided.
	Reason string `json:"reason,omitempty"`
}

// Refs is the answer of [Navigator.Refs].
type Refs struct {
	Symbol string `json:"symbol"`
	Total  int    `json:"total"` // the number of Refs before the limit cut them
	Refs   []*Ref `json:"refs"`
	// Via are the calls of a method through an interface that its type, or
	// a pointer to it, implements: any may reach the method. ViaTotal is
	// their number before the limit.
	Via      []*Ref `json:"via_interface,omitempty"`
	ViaTotal int    `json:"via_interface_total,omitempty"`
	// Undecided are places that spell the name but whose operand has a
	// type this package could not follow: any may be a reference.
	Undecided []*Ref `json:"undecided,omitempty"`
	// Alike are the module's other methods with the name and signature of
	// the method Symbol names, on types and interfaces whose uses are not,
	// or not all, among the above. Changing the signature may have to
	// change them too. It is never cut.
	Alike []*Decl `json:"alike,omitempty"`
}

// Refs finds the uses of a symbol in the module, tests included and the
// declaration itself left out. The symbol may belong to a dependency. A
// member promoted through an embedded field counts as a use of the member
// where it is declared; a call through an interface counts for the
// interface's method, and is listed apart for the types that implement it.
// The limit cuts Refs and Via each, 0 keeps all; Undecided is never cut.
func (n *Navigator) Refs(symbol string, limit int) (*Refs, error) {
	target, err := n.searched(symbol)
	if err != nil {
		return nil, err
	}
	mod, err := n.modulePackages()
	if err != nil {
		return nil, err
	}
	out := &Refs{Symbol: target.Symbol, Refs: []*Ref{}}
	partly := n.moduleRefs(target, mod, out)
	out.Alike = n.alike(target, mod, partly)
	out.Total, out.ViaTotal = len(out.Refs), len(out.Via)
	if limit > 0 {
		out.Refs = out.Refs[:min(limit, len(out.Refs))]
		out.Via = out.Via[:min(limit, len(out.Via))]
	}
	return out, nil
}

// moduleRefs searches the files of mod that spell the target's name, with
// the function bodies that do. It returns the interface methods, by symbol,
// that some call was left out for: the operand's own interface embeds the
// one that declares the method, and asks for more than the target's type has.
func (n *Navigator) moduleRefs(target *Decl, mod []*pkg, out *Refs) (partly map[string]bool) {
	partly = map[string]bool{}
	var files []*file
	for _, p := range mod {
		for _, f := range p.files {
			if nextWord(f.src, target.name, 0) >= 0 {
				files = append(files, f)
			}
		}
	}
	full := make([]withBodies, len(files))
	parallel(len(files), func(i int) { full[i] = files[i].parseBodies(target.name) })
	for i, f := range files {
		if err := full[i].err; err != nil {
			n.notef("%s: syntax error, references may be missing: %s", n.rel(f.name), firstError(err))
		}
		tree, scopes := f.ast, f.scopes
		f.ast, f.scopes = full[i].ast, full[i].scopes
		n.fileRefs(target, f, out, partly)
		f.ast, f.scopes = tree, scopes
	}
	return partly
}

// alike lists the methods of mod that share the target's name and
// signature. It leaves out the interfaces that the target's type
// implements, whose calls are in Refs.Via, unless they are in partly.
func (n *Navigator) alike(target *Decl, mod []*pkg, partly map[string]bool) []*Decl {
	if target.Kind != "method" {
		return nil
	}
	owner := n.index(target.pkg)[target.owner]
	if owner == nil {
		return nil
	}
	named := func(d *Decl) typ {
		return typ{expr: d.node.(*ast.TypeSpec).Name, file: d.file, args: ownParams(d)}
	}
	want, found := n.member(named(owner), target.name)
	if found != memberFound {
		return nil
	}
	_, concrete := target.node.(*ast.FuncDecl)
	var out []*Decl
	for _, p := range mod {
		if !slices.ContainsFunc(p.files, func(f *file) bool { return nextWord(f.src, target.name, 0) >= 0 }) {
			continue
		}
		top := n.index(p)
		for _, d := range n.all(p) {
			m, t := d, top[d.owner]
			if d.Kind == "type" {
				t, m = d, nil
				for _, x := range n.members(d) {
					if x.Kind == "method" && x.name == target.name {
						m = x
					}
				}
			}
			if m == nil || m.Kind != "method" || m.name != target.name || t == nil || same(target, m) {
				continue
			}
			if !ast.IsExported(m.name) && p.path != target.pkg.path {
				continue
			}
			got, found := n.member(named(t), m.name)
			cmp := comparison{n: n, bound: map[ast.Expr]typ{}}
			if found != memberFound || cmp.identical(want.typ, got.typ) == no {
				continue
			}
			if concrete && got.iface != nil && !partly[m.Symbol] && n.implements(owner, named(t)).match != no {
				continue
			}
			c := *m // the caller may change what it gets
			out = append(out, &c)
		}
	}
	return sign(out)
}

// same reports whether d is the target's declaration. Build variants and
// repeated declarations share a symbol.
func same(target, d *Decl) bool { return d != nil && d.Symbol == target.Symbol }

func (n *Navigator) fileRefs(target *Decl, f *file, out *Refs, partly map[string]bool) {
	r := &refScan{n: n, target: target, f: f, out: out, partly: partly, at: occurrences(f, target.name), defs: map[*ast.Ident]bool{}, lits: map[*ast.CompositeLit]typ{}}
	for _, decl := range f.ast.Decls {
		gd, _ := decl.(*ast.GenDecl)
		if fd, ok := decl.(*ast.FuncDecl); ok {
			d := &Decl{name: fd.Name.Name}
			if fd.Recv != nil && len(fd.Recv.List) > 0 {
				d.owner = syntax.AnonFieldName(fd.Recv.List[0].Type)
			}
			r.in = f.pkg.path + "." + d.local()
			ast.Inspect(fd, r.visit)
			continue
		}
		if gd == nil {
			continue // a syntax error
		}
		for _, spec := range gd.Specs {
			r.in = ""
			switch s := spec.(type) {
			case *ast.TypeSpec:
				r.in = f.pkg.path + "." + s.Name.Name
			case *ast.ValueSpec:
				if s.Names[0].Name != "_" {
					r.in = f.pkg.path + "." + s.Names[0].Name
				}
			}
			ast.Inspect(spec, r.visit)
		}
	}
}

// refScan visits one file. defs holds the identifiers that a node visited
// earlier explains, so that the walk does not take them for plain uses.
type refScan struct {
	n      *Navigator
	target *Decl
	f      *file
	out    *Refs
	partly map[string]bool // see moduleRefs
	in     string
	at     []token.Pos // where the source spells the target's name
	defs   map[*ast.Ident]bool
	lits   map[*ast.CompositeLit]typ // types of literals that elide them
}

func (r *refScan) define(ids ...*ast.Ident) {
	for _, id := range ids {
		if id != nil {
			r.defs[id] = true
		}
	}
}

// occurrences finds the places of f that spell name.
func occurrences(f *file, name string) []token.Pos {
	var out []token.Pos
	for i := nextWord(f.src, name, 0); i >= 0; i = nextWord(f.src, name, i+len(name)) {
		out = append(out, f.ast.FileStart+token.Pos(i))
	}
	return out
}

// mentions reports whether node spells the name somewhere, so that the
// walk can skip it otherwise.
func (r *refScan) mentions(node ast.Node) bool {
	from := node.Pos()
	if !from.IsValid() {
		return true
	}
	return r.spelled(from, node.End())
}

func (r *refScan) spelled(from, to token.Pos) bool {
	i, _ := slices.BinarySearch(r.at, from)
	return i < len(r.at) && r.at[i] < to
}

func (r *refScan) visit(node ast.Node) bool {
	if node == nil || !r.mentions(node) {
		return false
	}
	name := r.target.name
	switch x := node.(type) {
	case *ast.FuncDecl:
		r.define(x.Name)
	case *ast.TypeSpec:
		r.define(x.Name)
	case *ast.ImportSpec:
		return false
	case *ast.ValueSpec:
		r.define(x.Names...)
	case *ast.Field:
		r.define(x.Names...)
	case *ast.LabeledStmt:
		r.define(x.Label)
	case *ast.BranchStmt:
		r.define(x.Label)
	case *ast.AssignStmt:
		if x.Tok == token.DEFINE {
			for _, lhs := range x.Lhs {
				if id, ok := lhs.(*ast.Ident); ok {
					r.define(id)
				}
			}
		}
	case *ast.RangeStmt:
		if x.Tok == token.DEFINE {
			for _, e := range []ast.Expr{x.Key, x.Value} {
				if id, ok := e.(*ast.Ident); ok {
					r.define(id)
				}
			}
		}
	case *ast.SelectorExpr:
		r.define(x.Sel)
		if x.Sel.Name == name {
			r.selector(x)
		}
	case *ast.CompositeLit:
		r.literal(x)
	case *ast.Ident:
		if x.Name != name || r.target.owner != "" || r.defs[x] || r.f.localScopes(x.Pos()).At(name, x.Pos()) {
			break
		}
		if same(r.target, r.n.topLevel(r.f, name)) {
			r.add(x, &r.out.Refs, "")
		}
	}
	return true
}

func (r *refScan) selector(x *ast.SelectorExpr) {
	if r.target.owner != "" {
		if _, ok := r.n.packageOf(r.f, x); ok {
			return // a package has no members to look for
		}
	} else if path, ok := r.n.packageOf(r.f, x); ok {
		if path != r.target.pkg.path && r.n.dirOf(path) != r.target.pkg.dir {
			return // another package, which need not be loaded
		}
		_, d, _ := r.n.qualified(r.f, x)
		if same(r.target, d) || (d == nil && path == r.target.pkg.path) {
			r.add(x.Sel, &r.out.Refs, "")
		}
		return
	}
	if r.target.owner == "" {
		return
	}
	t, ok := r.n.typeOf(x.X, r.f, 0)
	if !ok {
		r.add(x.Sel, &r.out.Undecided, fmt.Sprintf("the type of %s is unknown", oneLine(x.X)))
		return
	}
	m, res := r.n.member(t, r.target.name)
	switch res {
	case memberFound:
		if r.owns(m.owner) {
			r.add(x.Sel, &r.out.Refs, "")
		} else if m.iface != nil {
			r.viaInterface(x, *m.iface, m.owner)
		}
	case memberUnknown:
		r.add(x.Sel, &r.out.Undecided, fmt.Sprintf("the type of %s is not fully known", oneLine(x.X)))
	case memberAbsent:
		// Unless the code is broken, the type was inferred wrongly, or
		// declares the member in a file that was not read.
		s, d, _ := r.n.strip(t)
		name := oneLine(s.expr)
		if d != nil {
			name = d.Symbol
		}
		r.add(x.Sel, &r.out.Undecided, fmt.Sprintf("%s has no such member here", name))
	}
}

// viaInterface records a call of iface's method when the type that
// declares the target implements iface. declares is the interface type that
// writes the method out, nil when it has no name.
func (r *refScan) viaInterface(x *ast.SelectorExpr, iface typ, declares *Decl) {
	if _, isMethod := r.target.node.(*ast.FuncDecl); !isMethod {
		return
	}
	owner := r.n.index(r.target.pkg)[r.target.owner]
	if owner == nil {
		return
	}
	res := r.n.implements(owner, iface)
	if res.match == no {
		if declares != nil {
			r.partly[declares.Symbol+"."+r.target.name] = true
		}
		return
	}
	name := oneLine(iface.expr)
	if _, d, _ := r.n.strip(iface); d != nil {
		name = d.Symbol
	}
	if res.match == unknown {
		r.add(x.Sel, &r.out.Undecided, fmt.Sprintf("a call through %s: %s", name, res.reason))
		return
	}
	r.add(x.Sel, &r.out.Via, "")
	r.out.Via[len(r.out.Via)-1].Interface = name
}

func (r *refScan) owns(owner *Decl) bool {
	return owner != nil && owner.name == r.target.owner && owner.pkg.path == r.target.pkg.path
}

// literal looks for the target among the keys of a struct literal, and
// hands the element type to literals that leave theirs out.
func (r *refScan) literal(x *ast.CompositeLit) {
	if !r.spelled(x.Lbrace, x.Rbrace) {
		return
	}
	t, ok := r.lits[x]
	if x.Type != nil {
		t, ok = typ{expr: x.Type, file: r.f}, true
	}
	var u typ
	if ok {
		if at, isArray := x.Type.(*ast.ArrayType); isArray { // [...]T too
			u = typ{expr: at, file: r.f}
		} else {
			u, ok = r.n.underlying(t)
		}
	}
	var key, value ast.Expr
	isStruct := false
	switch c := u.expr.(type) {
	case *ast.ArrayType:
		value = c.Elt
	case *ast.MapType:
		key, value = c.Key, c.Value
	case *ast.StructType:
		isStruct = true
	}
	elide := func(e, of ast.Expr) {
		if lit, isLit := e.(*ast.CompositeLit); isLit && lit.Type == nil && of != nil {
			r.lits[lit] = typ{expr: of, file: u.file, args: u.args}
		}
	}
	for _, elt := range x.Elts {
		kv, isKV := elt.(*ast.KeyValueExpr)
		if !isKV {
			elide(elt, value)
			continue
		}
		elide(kv.Key, key)
		elide(kv.Value, value)
		id, isIdent := kv.Key.(*ast.Ident)
		if !isIdent || (ok && !isStruct) {
			continue // a map key or array index is an ordinary expression
		}
		if ok {
			r.define(id)
		}
		if id.Name != r.target.name {
			continue
		}
		if !ok {
			r.define(id)
			r.add(id, &r.out.Undecided, "the type of the literal is unknown")
			continue
		}
		if r.target.owner != "" {
			if m, res := r.n.member(t, id.Name); res == memberFound && r.owns(m.owner) {
				r.add(id, &r.out.Refs, "")
			}
		}
	}
}

func (r *refScan) add(id *ast.Ident, to *[]*Ref, reason string) {
	pos := r.n.fset.PositionFor(id.Pos(), false)
	line := r.f.src[pos.Offset-(pos.Column-1):]
	if i := bytes.IndexByte(line, '\n'); i >= 0 {
		line = line[:i]
	}
	*to = append(*to, &Ref{
		File: r.f.rel, Line: pos.Line, Column: pos.Column,
		In: r.in, Test: r.f.test, Text: strings.TrimSpace(string(line)), Reason: reason,
	})
}
