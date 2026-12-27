package navigate

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"strings"

	"github.com/podhmo/minigo/syntax"
)

// Impl is a type that implements an interface.
type Impl struct {
	*Decl
	Pointer bool `json:"pointer,omitempty"` // only a pointer to the type does

	// Reason tells why it could not be decided.
	Reason string `json:"reason,omitempty"`
}

// Impls is the answer of [Navigator.Impl].
type Impls struct {
	Symbol string  `json:"symbol"`
	Total  int     `json:"total"` // the number of Types before the limit cut them
	Types  []*Impl `json:"types"`
	// Undecided have the methods, by name, but some type in a signature or
	// an embedded field could not be followed.
	Undecided []*Impl `json:"undecided,omitempty"`
}

// targetError tells why no implementation of a symbol can be searched for.
// The symbol may be declared differently in another build.
type targetError struct{ error }

// Impl finds the types of the module, interfaces and tests included, that
// implement an interface, which may belong to a dependency. A generic type
// or interface counts when some type arguments make it fit; constraints
// are not checked. Types declared inside a function are not searched. A
// limit of 0 keeps all; Undecided is never cut.
func (n *Navigator) Impl(symbol string, limit int) (*Impls, error) {
	target, err := n.searched(symbol)
	if err != nil {
		return nil, err
	}
	if target.Kind != "type" {
		return nil, &targetError{fmt.Errorf("%s is a %s, not an interface", target.Symbol, target.Kind)}
	}
	iface := typ{expr: target.node.(*ast.TypeSpec).Name, file: target.file, args: ownParams(target)}
	switch req, err := n.required(iface); {
	case err != nil:
		return nil, &targetError{fmt.Errorf("%s: %w", target.Symbol, err)}
	case len(req) == 0:
		return nil, &targetError{fmt.Errorf("%s has no methods: every type implements it", target.Symbol)}
	}
	mod, err := n.modulePackages()
	if err != nil {
		return nil, err
	}
	out := &Impls{Symbol: target.Symbol, Types: []*Impl{}}
	for _, p := range mod {
		n.index(p)
		for _, d := range n.all(p) {
			spec, ok := d.node.(*ast.TypeSpec)
			if !ok || spec.Assign.IsValid() || same(target, d) {
				continue
			}
			res := n.implements(d, iface)
			found := *d // the caller may change what it gets
			impl := &Impl{Decl: &found, Pointer: res.pointer, Reason: res.reason}
			switch res.match {
			case yes:
				out.Types = append(out.Types, impl)
			case unknown:
				out.Undecided = append(out.Undecided, impl)
			}
		}
	}
	if out.Total = len(out.Types); limit > 0 && out.Total > limit {
		out.Types = out.Types[:limit]
	}
	for _, i := range append(out.Types[:len(out.Types):len(out.Types)], out.Undecided...) {
		sign([]*Decl{i.Decl})
	}
	return out, nil
}

// ownParams gives a generic type its own type parameters as arguments, so
// that every method refers to the same ones whatever its receiver calls
// them.
func ownParams(d *Decl) map[string]typ {
	params := d.node.(*ast.TypeSpec).TypeParams
	if params == nil {
		return nil
	}
	out := map[string]typ{}
	for _, f := range params.List {
		for _, id := range f.Names {
			out[id.Name] = typ{expr: id, file: d.file}
		}
	}
	return out
}

// verdict is the result of a comparison; the least of several holds for
// all of them together.
type verdict int

const (
	no verdict = iota
	unknown
	yes
)

type implResult struct {
	match   verdict
	pointer bool
	reason  string
}

// implements reports whether the type d declares, or a pointer to it, has
// the methods of iface.
func (n *Navigator) implements(d *Decl, iface typ) implResult {
	key := [2]ast.Node{d.node, nil}
	if _, i, ok := n.strip(iface); ok && i != nil && i.node.(*ast.TypeSpec).TypeParams == nil {
		key[1] = i.node
		if res, ok := n.impls[key]; ok {
			return res
		}
	}
	res := n.implementsAll(d, iface)
	if key[1] != nil {
		if n.impls == nil {
			n.impls = map[[2]ast.Node]implResult{}
		}
		n.impls[key] = res
	}
	return res
}

func (n *Navigator) implementsAll(d *Decl, iface typ) implResult {
	specs, err := n.required(iface)
	res := implResult{match: yes}
	if err != nil {
		res = implResult{match: unknown, reason: err.Error()}
	}
	self := typ{expr: d.node.(*ast.TypeSpec).Name, file: d.file, args: ownParams(d)}
	if u, _ := n.underlyingOf(self, true); isPointer(u) {
		return implResult{} // type P *T has no methods
	}
	cmp := comparison{n: n, bound: map[ast.Expr]typ{}}
	for _, spec := range specs {
		m, found := n.member(self, spec.name)
		match, reason := yes, ""
		switch {
		case found == memberAbsent, found == memberFound && m.fn == nil && m.iface == nil: // a field
			return implResult{}
		case found == memberUnknown:
			match, reason = unknown, fmt.Sprintf("whether it has %s depends on an embedded type that is not known", spec.name)
		case m.fn != nil && m.fn.Type.TypeParams != nil:
			return implResult{}
		case !ast.IsExported(spec.name) && m.typ.file.pkg.path != spec.typ.file.pkg.path:
			return implResult{}
		default:
			if match = cmp.identical(spec.typ, m.typ); match == unknown {
				reason = fmt.Sprintf("a type in the signature of %s is not known", spec.name)
			}
		}
		if match == no {
			return implResult{}
		}
		if match < res.match {
			res.match, res.reason = match, reason
		}
		res.pointer = res.pointer || m.ptr
	}
	return res
}

// spec is a method an interface requires.
type spec struct {
	name string
	typ  typ
}

// required lists the methods of an interface, embedded ones included. The
// error tells why the list may be incomplete or never satisfied.
func (n *Navigator) required(iface typ) ([]spec, error) {
	var out []spec
	var firstErr error
	fail := func(format string, args ...any) {
		if firstErr == nil {
			firstErr = fmt.Errorf(format, args...)
		}
	}
	seen := map[string]bool{}
	var walk func(t typ, depth int)
	walk = func(t typ, depth int) {
		if depth > maxFollow {
			return
		}
		switch t.expr.(type) {
		case *ast.UnaryExpr, *ast.BinaryExpr:
			fail("a constraint, which no type implements")
			return
		}
		u, ok := n.underlyingOf(t, true)
		if !ok {
			fail("the embedded %s is not known", oneLine(t.expr))
			return
		}
		switch x := u.expr.(type) {
		case *ast.InterfaceType:
			for _, f := range x.Methods.List {
				ft := typ{expr: f.Type, file: u.file, args: u.args}
				if len(f.Names) == 0 {
					walk(ft, depth+1)
				}
				for _, id := range f.Names {
					if !seen[id.Name] {
						seen[id.Name] = true
						out = append(out, spec{id.Name, ft})
					}
				}
			}
		case *ast.Ident:
			switch {
			case x.Name == "any":
			case x.Name == "error":
				if !seen["Error"] {
					seen["Error"] = true
					out = append(out, spec{"Error", typ{expr: errorMethod, file: u.file}})
				}
			case x.Name == "comparable" || depth > 0:
				fail("a constraint, which no type implements")
			default:
				fail("not an interface")
			}
		default:
			if depth > 0 {
				fail("a constraint, which no type implements")
			} else {
				fail("not an interface")
			}
		}
	}
	walk(iface, 0)
	return out, firstErr
}

// comparison decides whether types are identical. A type parameter fits
// any type, but the same one each time; bound remembers which.
type comparison struct {
	n     *Navigator
	bound map[ast.Expr]typ
	depth int
}

func (c *comparison) identical(a, b typ) verdict {
	if c.depth++; c.depth > maxFollow {
		c.depth--
		return unknown
	}
	defer func() { c.depth-- }()

	a, da, okA := c.n.resolve(a, true)
	b, db, okB := c.n.resolve(b, true)
	if !okA || !okB {
		if pa, na := c.spelled(a); na != "" {
			if pb, nb := c.spelled(b); pa == pb && na == nb {
				return yes // a package that is not there to read
			}
		}
		return unknown
	}
	if a.expr == b.expr && len(a.args) == 0 && len(b.args) == 0 {
		return yes
	}
	pa, pb := isTypeParam(a), isTypeParam(b)
	switch {
	case pa:
		return c.bind(a, b)
	case pb:
		return c.bind(b, a)
	case da != nil && db != nil:
		if da.Symbol != db.Symbol {
			return no
		}
		out := yes
		for _, name := range syntax.TypeParamNames(da.node.(*ast.TypeSpec).TypeParams) {
			out = min(out, c.identical(a.args[name], b.args[name]))
		}
		return out
	case da != nil || db != nil:
		return no
	}

	in := func(t typ, e ast.Expr) typ { return typ{expr: e, file: t.file, args: t.args} }
	list := func(x, y *ast.FieldList) verdict {
		xs, ys := syntax.FieldTypes(x), syntax.FieldTypes(y)
		if len(xs) != len(ys) {
			return no
		}
		out := yes
		for i := range xs {
			ex, varX := xs[i].(*ast.Ellipsis)
			ey, varY := ys[i].(*ast.Ellipsis)
			if varX != varY {
				return no
			}
			if varX {
				out = min(out, c.identical(in(a, ex.Elt), in(b, ey.Elt)))
			} else {
				out = min(out, c.identical(in(a, xs[i]), in(b, ys[i])))
			}
		}
		return out
	}
	switch x := a.expr.(type) {
	case *ast.Ident:
		switch y := b.expr.(type) {
		case *ast.Ident:
			if predeclared(x.Name) == predeclared(y.Name) {
				return yes
			}
		case *ast.InterfaceType:
			return c.interfaces(a, b)
		}
	case *ast.StarExpr:
		if y, ok := b.expr.(*ast.StarExpr); ok {
			return c.identical(in(a, x.X), in(b, y.X))
		}
	case *ast.ArrayType:
		if y, ok := b.expr.(*ast.ArrayType); ok && (x.Len == nil) == (y.Len == nil) {
			return min(length(x.Len, y.Len), c.identical(in(a, x.Elt), in(b, y.Elt)))
		}
	case *ast.MapType:
		if y, ok := b.expr.(*ast.MapType); ok {
			return min(c.identical(in(a, x.Key), in(b, y.Key)), c.identical(in(a, x.Value), in(b, y.Value)))
		}
	case *ast.ChanType:
		if y, ok := b.expr.(*ast.ChanType); ok && x.Dir == y.Dir {
			return c.identical(in(a, x.Value), in(b, y.Value))
		}
	case *ast.FuncType:
		if y, ok := b.expr.(*ast.FuncType); ok {
			return min(list(x.Params, y.Params), list(x.Results, y.Results))
		}
	case *ast.StructType:
		if y, ok := b.expr.(*ast.StructType); ok && fieldNames(x) == fieldNames(y) {
			return list(x.Fields, y.Fields)
		}
	case *ast.InterfaceType:
		switch b.expr.(type) {
		case *ast.InterfaceType, *ast.Ident:
			return c.interfaces(a, b)
		}
	}
	return no
}

func (c *comparison) bind(param, t typ) verdict {
	was, ok := c.bound[param.expr]
	if !ok {
		c.bound[param.expr] = t
		return yes
	}
	if isTypeParam(was) {
		if isTypeParam(t) && was.expr == t.expr {
			return yes
		}
		return unknown // both sides are generic
	}
	return c.identical(was, t)
}

// interfaces compares unnamed interfaces, any and error by their methods.
func (c *comparison) interfaces(a, b typ) verdict {
	for _, t := range []typ{a, b} {
		if id, ok := t.expr.(*ast.Ident); ok && id.Name != "any" {
			return no // error is a defined type
		}
	}
	xs, errA := c.n.required(a)
	ys, errB := c.n.required(b)
	if errA != nil || errB != nil {
		return unknown
	}
	if len(xs) != len(ys) {
		return no
	}
	out := yes
	for _, x := range xs {
		match := no
		for _, y := range ys {
			if x.name == y.name {
				match = c.identical(x.typ, y.typ)
			}
		}
		out = min(out, match)
	}
	return out
}

// spelled gives the import path and name of a qualified type.
func (c *comparison) spelled(t typ) (path, name string) {
	x, ok := t.expr.(*ast.SelectorExpr)
	if !ok {
		return "", ""
	}
	id, ok := x.X.(*ast.Ident)
	if !ok {
		return "", ""
	}
	if path, ok = c.n.importOf(t.file, id.Name); !ok {
		return "", ""
	}
	return path, x.Sel.Name
}

func isTypeParam(t typ) bool {
	id, ok := t.expr.(*ast.Ident)
	if !ok || !id.Pos().IsValid() {
		return false
	}
	b, ok := t.file.localScopes(id.Pos()).BindingAt(id.Name, id.Pos())
	return ok && b.TypeParam
}

func isPointer(t typ) bool {
	_, ok := t.expr.(*ast.StarExpr)
	return ok
}

func predeclared(name string) string {
	switch name {
	case "byte":
		return "uint8"
	case "rune":
		return "int32"
	}
	return name
}

// length compares array lengths: literals by value, the rest by how they
// are written.
func length(x, y ast.Expr) verdict {
	if x == nil || oneLine(x) == oneLine(y) {
		return yes
	}
	litX, okX := x.(*ast.BasicLit)
	litY, okY := y.(*ast.BasicLit)
	if !okX || !okY {
		return unknown
	}
	if constant.Compare(constant.MakeFromLiteral(litX.Value, litX.Kind, 0), token.EQL, constant.MakeFromLiteral(litY.Value, litY.Kind, 0)) {
		return yes
	}
	return no
}

// fieldNames spells the names and tags of a struct's fields.
func fieldNames(s *ast.StructType) string {
	var b strings.Builder
	for _, f := range s.Fields.List {
		names := []string{"embedded " + syntax.AnonFieldName(f.Type)}
		if len(f.Names) > 0 {
			names = names[:0]
			for _, id := range f.Names {
				names = append(names, id.Name)
			}
		}
		for _, name := range names {
			b.WriteString(name)
			if f.Tag != nil {
				b.WriteString(f.Tag.Value)
			}
			b.WriteByte('\n')
		}
	}
	return b.String()
}
