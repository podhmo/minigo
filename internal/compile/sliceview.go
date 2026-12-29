package compile

import (
	"go/ast"
	"go/token"
	"strings"

	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
)

// sliceView matches unsafe.Slice(p, n) for a p of a pointer type the
// compiler knows, and returns that type.
func (c *compiler) sliceView(x *ast.CallExpr) *ast.StarExpr {
	if len(x.Args) != 2 || !c.unsafeFunc(x.Fun, "Slice") || c.unsafeName() == "" {
		return nil
	}
	conv, ok := ast.Unparen(x.Args[0]).(*ast.CallExpr)
	if !ok || len(conv.Args) != 1 || !c.isTypeForm(conv.Fun) {
		return nil
	}
	star, _ := ast.Unparen(conv.Fun).(*ast.StarExpr)
	return star
}

// readOnlyView reports whether the slice that x, a sliceView, makes is only
// read, so that a copy of the elements serves as well: x itself is the
// operand of a read, or it is bound to a variable that is one everywhere,
// while the function stores nothing in the slice x points into. A function
// that returns x passes the question on to its callers.
func (c *compiler) readOnlyView(x *ast.CallExpr) bool {
	if c.body == nil {
		return false
	}
	return c.here().readOnly(c.body, x, pointedSlice(x), 0)
}

// viewScope is where the code that uses a view stands: in the function being
// compiled when decl is nil, and in decl of the same package otherwise.
type viewScope struct {
	c    *compiler
	decl *index.Decl
}

func (c *compiler) here() viewScope { return viewScope{c: c} }

// pkgPath is the import path of the package that name stands for, or "".
func (s viewScope) pkgPath(name string) string {
	var ref *runtime.ImportRef
	var ok bool
	if s.decl == nil {
		if s.c.fs.lookupBinding(name) != nil {
			return ""
		}
		ref, ok = s.c.importRef(name)
	} else if !declaresName(s.decl.Func, name) {
		ref, ok = s.c.pkgImportRef(s.c.pkg, s.decl.File, name)
	}
	if !ok {
		return ""
	}
	return ref.Path
}

// pkgFunc is the function of this package that name stands for, or nil.
func (s viewScope) pkgFunc(name string) *index.Decl {
	if s.c.pkg == nil || s.c.pkg.Index == nil {
		return nil
	}
	if s.decl == nil && s.c.fs.lookupBinding(name) != nil || s.decl != nil && declaresName(s.decl.Func, name) {
		return nil
	}
	d := runtime.ConcreteIndex(s.c.pkg.Index).Funcs[name]
	if d == nil || d.Func == nil || d.Func.Body == nil {
		return nil
	}
	return d
}

// declaresName reports whether anything inside fn declares name.
func declaresName(fn *ast.FuncDecl, name string) bool {
	found := false
	is := func(ids ...*ast.Ident) {
		for _, id := range ids {
			found = found || id.Name == name
		}
	}
	ast.Inspect(fn, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Field:
			is(n.Names...)
		case *ast.ValueSpec:
			is(n.Names...)
		case *ast.TypeSpec:
			is(n.Name)
		case *ast.AssignStmt:
			if n.Tok == token.DEFINE {
				for _, l := range n.Lhs {
					if id, ok := l.(*ast.Ident); ok {
						is(id)
					}
				}
			}
		case *ast.RangeStmt:
			for _, e := range []ast.Expr{n.Key, n.Value} {
				if id, ok := e.(*ast.Ident); ok && n.Tok == token.DEFINE {
					is(id)
				}
			}
		}
		return !found
	})
	return found
}

// maxViewCalls bounds how many calls away from the view its uses are
// followed. Code that passes a view further than that traps.
const maxViewCalls = 4

// readOnly is readOnlyView for the view that x makes in body, of the slice
// variable src.
func (s viewScope) readOnly(body *ast.BlockStmt, x *ast.CallExpr, src string, depth int) bool {
	var bind *ast.Ident
	ok := true
	var stack []ast.Node
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, n)
		if n != ast.Node(x) {
			return true
		}
		switch p := stack[len(stack)-2].(type) {
		case *ast.AssignStmt:
			if p.Tok == token.DEFINE && len(p.Lhs) == 1 {
				bind, _ = p.Lhs[0].(*ast.Ident)
			}
			ok = bind != nil
		case *ast.ReturnStmt:
			ok = len(p.Results) == 1 && s.callersRead(x, stack, depth)
		default:
			ok = s.readsOperand(stack, src, depth)
		}
		return true
	})
	if bind == nil || !ok {
		return ok
	}
	return src != "" && s.readsVar(body, bind, src, depth)
}

// readsVar reports whether body only reads the slice that bind declares, and
// stores nothing in the slice src meanwhile.
func (s viewScope) readsVar(body *ast.BlockStmt, bind *ast.Ident, src string, depth int) bool {
	name, ok := bind.Name, true
	stored := func(e ast.Expr) {
		id := storeBase(e)
		if id == nil || id == bind {
			return
		}
		// src may well be given another slice: the view is of the old one
		if id.Name == name || id.Name == src && ast.Unparen(e) != ast.Expr(id) {
			ok = false
		}
	}
	var stack []ast.Node
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, n)
		switch n := n.(type) {
		case *ast.AssignStmt:
			for _, l := range n.Lhs {
				stored(l)
			}
		case *ast.IncDecStmt:
			stored(n.X)
		case *ast.RangeStmt:
			stored(n.Key)
			stored(n.Value)
		case *ast.CallExpr:
			if id, isIdent := n.Fun.(*ast.Ident); isIdent && (id.Name == "copy" || id.Name == "clear") && len(n.Args) > 0 {
				if to := storeBase(n.Args[0]); to != nil && (to.Name == name || to.Name == src) {
					ok = false
				}
			}
		case *ast.Ident:
			if n.Name == name && n != bind && !s.readsOperand(stack, src, depth) {
				ok = false
			}
		}
		return ok || n == nil
	})
	return ok
}

// callersRead reports whether x, which path leads to and its function
// returns, is only read by every caller. That is known for an unexported
// function that the package uses in no other way than to call it.
func (s viewScope) callersRead(x *ast.CallExpr, path []ast.Node, depth int) bool {
	if depth >= maxViewCalls || s.c.pkg == nil || s.c.pkg.Index == nil {
		return false
	}
	for _, n := range path {
		if _, isLit := n.(*ast.FuncLit); isLit {
			return false
		}
	}
	ix := runtime.ConcreteIndex(s.c.pkg.Index)
	file := s.c.file
	if s.decl != nil {
		file = s.decl.File
	}
	var fn *index.Decl
	for _, d := range ix.Funcs {
		if d.Func != nil && d.Func.Body != nil && d.File == file && d.Func.Pos() <= x.Pos() && x.End() <= d.Func.End() {
			fn = d
		}
	}
	if fn == nil || fn.Func.Name.IsExported() {
		return false
	}
	name := fn.Func.Name.Name
	reads := func(d *index.Decl) bool {
		if d.Func == nil || d.Func.Body == nil {
			return d.Spec == nil || !mentionsName(d.Spec, name)
		}
		if !mentionsName(d.Func, name) || d == fn && !mentionsName(d.Func.Body, name) {
			return true
		}
		if d == fn || declaresName(d.Func, name) {
			return false
		}
		in := viewScope{s.c, d}
		ok, calls, uses := true, 0, 0
		ast.Inspect(d.Func.Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if id, isIdent := ast.Unparen(n.Fun).(*ast.Ident); isIdent && id.Name == name {
					calls++
					ok = ok && in.readOnly(d.Func.Body, n, argSlice(n), depth+1)
				}
			case *ast.Ident:
				if n.Name == name {
					uses++
				}
			}
			return ok
		})
		return ok && calls == uses
	}
	for _, list := range [][]*index.Decl{ix.Decls, ix.Methods, ix.Inits} {
		for _, d := range list {
			if !reads(d) {
				return false
			}
		}
	}
	return true
}

// mentionsName reports whether n has an identifier name.
func mentionsName(n ast.Node, name string) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == name {
			found = true
		}
		return !found
	})
	return found
}

// argSlice is the variable behind the only argument of call, or "".
func argSlice(call *ast.CallExpr) string {
	if len(call.Args) != 1 {
		return ""
	}
	if id := storeBase(call.Args[0]); id != nil {
		return id.Name
	}
	return ""
}

// pointedSlice is s in a sliceView of &s[i], and "" for any other pointer.
func pointedSlice(x *ast.CallExpr) string {
	e := x.Args[0]
	for {
		switch t := ast.Unparen(e).(type) {
		case *ast.CallExpr:
			if len(t.Args) != 1 {
				return ""
			}
			e = t.Args[0]
		case *ast.UnaryExpr:
			ix, ok := ast.Unparen(t.X).(*ast.IndexExpr)
			if !ok || t.Op != token.AND {
				return ""
			}
			if id, ok := ast.Unparen(ix.X).(*ast.Ident); ok {
				return id.Name
			}
			return ""
		default:
			return ""
		}
	}
}

// storeBase is the variable that a store to e changes, or changes an element
// or a field of.
func storeBase(e ast.Expr) *ast.Ident {
	switch t := ast.Unparen(e).(type) {
	case *ast.Ident:
		return t
	case *ast.SliceExpr:
		return storeBase(t.X)
	case *ast.IndexExpr:
		return storeBase(t.X)
	case *ast.SelectorExpr:
		return storeBase(t.X)
	case *ast.StarExpr:
		return storeBase(t.X)
	}
	return nil
}

// readsOperand reports whether the last node of path, a view of src, is an
// operand that its parent reads and neither stores to nor keeps.
func (s viewScope) readsOperand(path []ast.Node, src string, depth int) bool {
	i := len(path) - 1
	for ; i > 0; i-- {
		switch p := path[i-1].(type) {
		case *ast.ParenExpr:
			continue
		case *ast.SliceExpr:
			if p.X == path[i] {
				continue
			}
		}
		break
	}
	if i == 0 {
		return false
	}
	switch p := path[i-1].(type) {
	case *ast.RangeStmt:
		return p.X == path[i]
	case *ast.BinaryExpr:
		return true // with nil
	case *ast.IndexExpr:
		if p.X != path[i] || i == 1 {
			return p.X != path[i]
		}
		switch g := path[i-2].(type) {
		case *ast.UnaryExpr:
			return g.Op != token.AND
		case *ast.IncDecStmt, *ast.SelectorExpr, *ast.IndexExpr, *ast.SliceExpr:
			return false
		case *ast.AssignStmt:
			for _, l := range g.Lhs {
				if l == ast.Expr(p) {
					return false
				}
			}
		}
		return true
	case *ast.CallExpr:
		for k, a := range p.Args {
			if a == path[i] {
				return s.readsArg(p, k, src, depth)
			}
		}
	}
	return false
}

// readsArg reports whether the call only reads its argument k, a view of src.
func (s viewScope) readsArg(call *ast.CallExpr, k int, src string, depth int) bool {
	switch fn := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		if d := s.pkgFunc(fn.Name); d != nil {
			return s.readsParam(d, call, k, src, depth)
		}
		switch fn.Name {
		case "len", "cap", "string":
			return true
		case "copy":
			return k == 1
		case "append":
			return k == 1 && call.Ellipsis.IsValid()
		}
	case *ast.SelectorExpr:
		if id, ok := fn.X.(*ast.Ident); ok {
			if path := s.pkgPath(id.Name); path != "" {
				if path == "bytes" {
					return bytesReaders[fn.Sel.Name]
				}
				return strings.HasPrefix(path, "hash/") || strings.HasPrefix(path, "crypto/") && strings.HasPrefix(fn.Sel.Name, "Sum")
			}
		}
		return fn.Sel.Name == "Write" // io.Writer forbids changing or keeping it
	}
	return false
}

// readsParam reports whether d, a function of this package, only reads its
// parameter k, which call gives a view of src, and gets src in no other way.
func (s viewScope) readsParam(d *index.Decl, call *ast.CallExpr, k int, src string, depth int) bool {
	if depth >= maxViewCalls || src == "" || call.Ellipsis.IsValid() || d.Func.Type.TypeParams != nil {
		return false
	}
	if runtime.ConcreteIndex(s.c.pkg.Index).Vars[src] != nil {
		return false // d may store to it
	}
	for i, a := range call.Args {
		if i == k {
			continue
		}
		if mentionsName(a, src) {
			return false
		}
	}
	for _, f := range d.Func.Type.Params.List {
		if len(f.Names) == 0 {
			return false
		}
		if k >= len(f.Names) {
			k -= len(f.Names)
			continue
		}
		if _, variadic := f.Type.(*ast.Ellipsis); variadic {
			return false
		}
		p := f.Names[k]
		return !declaresName(&ast.FuncDecl{Name: d.Func.Name, Type: &ast.FuncType{}, Body: d.Func.Body}, p.Name) &&
			viewScope{s.c, d}.readsVar(d.Func.Body, p, "", depth+1)
	}
	return false
}

// bytesReaders are the functions of package bytes whose result shares no
// memory with their arguments.
var bytesReaders = map[string]bool{
	"Clone": true, "Compare": true, "Contains": true, "ContainsAny": true, "ContainsFunc": true, "ContainsRune": true,
	"Count": true, "Equal": true, "EqualFold": true, "HasPrefix": true, "HasSuffix": true, "Index": true, "IndexAny": true,
	"IndexByte": true, "IndexFunc": true, "IndexRune": true, "LastIndex": true, "LastIndexAny": true, "LastIndexByte": true,
	"LastIndexFunc": true,
}
