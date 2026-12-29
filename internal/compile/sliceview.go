package compile

import (
	"go/ast"
	"go/token"
	"strings"

	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
)

// sliceView matches unsafe.Slice(p, n), or the String that fn names, for a p
// of a pointer type the compiler knows, and returns that type.
func (c *compiler) sliceView(x *ast.CallExpr, fn string) *ast.StarExpr {
	if len(x.Args) != 2 || !c.unsafeFunc(x.Fun, fn) || c.unsafeName() == "" {
		return nil
	}
	conv, ok := ast.Unparen(x.Args[0]).(*ast.CallExpr)
	if !ok || len(conv.Args) != 1 || !c.isTypeForm(conv.Fun) {
		return nil
	}
	star, _ := ast.Unparen(conv.Fun).(*ast.StarExpr)
	return star
}

// readOnlyView reports whether a copy of the elements serves as well as the
// slice that x, a sliceView, makes. That is so when nothing writes to the
// slice and nothing writes to any memory while the slice is in use: x is the
// operand of a read, or bound to a variable that is one everywhere, in code
// that stores to no element, field or pointer meanwhile. Which memory a store
// changes is not known here, since two slices may share an array. A function
// that returns x passes the question on to its callers.
func (c *compiler) readOnlyView(x *ast.CallExpr) bool {
	if c.body == nil {
		return false
	}
	return c.here().readOnly(c.body, x, 0)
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

// readOnly is readOnlyView for the view that x makes in body.
func (s viewScope) readOnly(body *ast.BlockStmt, x *ast.CallExpr, depth int) bool {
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
			ok = s.readsOperand(body, stack, depth)
		}
		return true
	})
	if bind == nil || !ok {
		return ok
	}
	return s.readsVar(body, bind, x.End(), depth)
}

// readsVar reports whether body only reads the slice that bind declares, in
// the function that declares it, and stores to no memory after from.
func (s viewScope) readsVar(body *ast.BlockStmt, bind *ast.Ident, from token.Pos, depth int) bool {
	ok := true
	var stack []ast.Node
	var bindLit, useLit ast.Node // the innermost function literal of each
	var lits []ast.Node
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			if len(lits) > 0 && lits[len(lits)-1] == stack[len(stack)-1] {
				lits = lits[:len(lits)-1]
			}
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, n)
		if lit, isLit := n.(*ast.FuncLit); isLit {
			lits = append(lits, lit)
		}
		id, isIdent := n.(*ast.Ident)
		if !isIdent || id.Name != bind.Name {
			return true
		}
		useLit = nil
		if len(lits) > 0 {
			useLit = lits[len(lits)-1]
		}
		if id == bind {
			bindLit = useLit
			return true
		}
		// a function literal may run after the view's time
		if useLit != bindLit || !s.readsOperand(body, stack, depth) {
			ok = false
		}
		return true
	})
	return ok && s.quiet(body, body, from, depth)
}

// quiet reports whether the code of n after from, a part of body, stores to
// no memory that a slice may share, neither itself nor in what it calls.
func (s viewScope) quiet(n ast.Node, body *ast.BlockStmt, from token.Pos, depth int) bool {
	if n == nil {
		return true
	}
	ok := true
	stored := func(e ast.Expr) {
		if e == nil {
			return
		}
		id, isIdent := ast.Unparen(e).(*ast.Ident)
		ok = ok && isIdent && (id.Name == "_" || !s.shares(body, id.Name))
	}
	ast.Inspect(n, func(n ast.Node) bool {
		if n == nil || !ok || n.End() <= from {
			return false
		}
		if n.Pos() < from {
			return true
		}
		switch n := n.(type) {
		case *ast.AssignStmt:
			if n.Tok != token.DEFINE {
				for _, l := range n.Lhs {
					stored(l)
				}
			}
		case *ast.IncDecStmt:
			stored(n.X)
		case *ast.RangeStmt:
			if n.Tok == token.ASSIGN {
				stored(n.Key)
				stored(n.Value)
			}
		case *ast.UnaryExpr:
			ok = ok && n.Op != token.ARROW
		case *ast.SendStmt, *ast.SelectStmt, *ast.GoStmt:
			ok = false // another goroutine may store meanwhile
		case *ast.CallExpr:
			ok = ok && s.quietCall(n, depth)
		}
		return ok
	})
	return ok
}

// shares reports whether an assignment to the variable name may change an
// array that a slice points into: body slices it or takes its address, or
// code outside of body may.
func (s viewScope) shares(body *ast.BlockStmt, name string) bool {
	if s.c.pkg == nil || s.c.pkg.Index == nil || runtime.ConcreteIndex(s.c.pkg.Index).Vars[name] != nil {
		return true
	}
	found := false
	is := func(e ast.Expr) {
		id := storeBase(e)
		found = found || id != nil && id.Name == name
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SliceExpr:
			is(n.X)
		case *ast.UnaryExpr:
			if n.Op == token.AND {
				is(n.X)
			}
		}
		return !found
	})
	return found
}

// quietCall reports whether the function that call calls stores to no memory
// of its caller. The arguments are not looked at.
func (s viewScope) quietCall(call *ast.CallExpr, depth int) bool {
	switch fn := ast.Unparen(call.Fun).(type) {
	case *ast.ArrayType:
		return true
	case *ast.StarExpr:
		return s.decl != nil || s.c.isTypeForm(fn)
	case *ast.Ident:
		if d := s.pkgFunc(fn.Name); d != nil {
			return depth < maxViewCalls && !hasDefer(d.Func.Body) && viewScope{s.c, d}.quiet(d.Func.Body, d.Func.Body, token.NoPos, depth+1)
		}
		if s.names(fn.Name) {
			return false
		}
		switch fn.Name {
		case "len", "cap", "make", "new", "min", "max", "panic", "print", "println", "complex", "real", "imag":
			return true
		}
		return runtime.BasicTypedef(fn.Name) != nil
	case *ast.SelectorExpr:
		id, ok := fn.X.(*ast.Ident)
		if !ok {
			return false
		}
		name := fn.Sel.Name
		switch path := s.pkgPath(id.Name); path {
		case "bytes":
			return bytesReaders[name]
		case "fmt":
			return strings.HasPrefix(name, "Print") || strings.HasPrefix(name, "Sprint") || name == "Errorf"
		case "strings", "math", "math/bits", "errors", "unicode", "unsafe":
			return true
		case "strconv":
			return !strings.HasPrefix(name, "Append")
		default:
			return isHashSum(path, name)
		}
	}
	return false
}

// names reports whether name stands for something the program declares.
func (s viewScope) names(name string) bool {
	if s.decl == nil && s.c.fs.lookupBinding(name) != nil || s.decl != nil && declaresName(s.decl.Func, name) {
		return true
	}
	if s.c.pkg == nil || s.c.pkg.Index == nil {
		return true
	}
	_, ok := runtime.ConcreteIndex(s.c.pkg.Index).Lookup(name)
	return ok
}

// isHashSum reports whether path.name computes a checksum of its argument.
func isHashSum(path, name string) bool {
	return strings.HasPrefix(path, "hash/") || strings.HasPrefix(path, "crypto/") && strings.HasPrefix(name, "Sum")
}

// hasDefer reports whether n has a defer statement.
func hasDefer(n ast.Node) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		_, isDefer := n.(*ast.DeferStmt)
		found = found || isDefer
		return !found
	})
	return found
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
	if fn == nil || fn.Func.Name.IsExported() || hasDefer(fn.Func.Body) {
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
					ok = ok && in.readOnly(d.Func.Body, n, depth+1)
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

// storeBase is the variable that e is, or is an element, a part or a field of.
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

// readsOperand reports whether the last node of path, a view used in body, is
// an operand that its parent reads and neither stores to nor keeps, and
// whether nothing is stored to other memory in the meantime.
func (s viewScope) readsOperand(body *ast.BlockStmt, path []ast.Node, depth int) bool {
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
		return p.X == path[i] && s.quiet(p.Body, body, token.NoPos, depth)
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
				// the arguments after it are evaluated before the call reads it
				for _, later := range p.Args[k+1:] {
					if !s.quiet(later, body, token.NoPos, depth) {
						return false
					}
				}
				return s.readsArg(p, k, depth)
			}
		}
	}
	return false
}

// readsArg reports whether the call only reads its argument k, a view.
func (s viewScope) readsArg(call *ast.CallExpr, k int, depth int) bool {
	switch fn := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		if d := s.pkgFunc(fn.Name); d != nil {
			return s.readsParam(d, call, k, depth)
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
				return isHashSum(path, fn.Sel.Name)
			}
		}
		return fn.Sel.Name == "Write" && s.isWriter(fn.X)
	}
	return false
}

// isWriter reports whether x is an io.Writer or a type of the standard
// library that is one. Its Write must not change or keep the argument, which
// a method of another type may do.
func (s viewScope) isWriter(x ast.Expr) bool {
	if s.decl != nil {
		return false
	}
	ot := s.c.staticOpTyp(x)
	te, file := ot.te, ot.teFile
	if te == nil {
		te, file = ot.ifaceTe, ot.ifaceFile
	}
	if star, ok := ast.Unparen(te).(*ast.StarExpr); ok {
		te = star.X
	}
	sel, ok := ast.Unparen(te).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	var ref *runtime.ImportRef
	if file == nil {
		ref, ok = s.c.importRef(id.Name)
	} else {
		ref, ok = s.c.pkgImportRef(s.c.pkg, file, id.Name)
	}
	if !ok {
		return false
	}
	switch ref.Path + "." + sel.Sel.Name {
	case "io.Writer", "hash.Hash", "hash.Hash32", "hash.Hash64", "bytes.Buffer", "strings.Builder", "bufio.Writer":
		return true
	}
	return false
}

// readsParam reports whether d, a function of this package, only reads its
// parameter k, which call gives a view, and stores to no other memory.
func (s viewScope) readsParam(d *index.Decl, call *ast.CallExpr, k int, depth int) bool {
	if depth >= maxViewCalls || call.Ellipsis.IsValid() || d.Func.Type.TypeParams != nil {
		return false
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
			viewScope{s.c, d}.readsVar(d.Func.Body, p, token.NoPos, depth+1)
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
