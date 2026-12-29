package syntax

import (
	"go/ast"
	"go/token"
	"sort"
	"sync"
)

// LocalScopes records where each name bound below package scope is in
// scope in a file, following the spec's scoping rules:
//
//   - type parameters, the receiver's included, over their whole func or
//     type decl;
//   - params, results and receivers over the func body only, so a
//     signature's types still name package-level or imported entities;
//   - := and local var/const names from the end of their statement, so
//     `min := min(1, 2)` calls the builtin on the right-hand side;
//   - local types from their name, so they can be recursive;
//   - range bindings over the loop body;
//
// each up to the end of the innermost enclosing block, if/for/switch,
// select or case clause.
//
// A binding never leaves the top-level declaration it is in, so each
// declaration is scanned when a position in it is first asked for. It is
// safe for concurrent use.
type LocalScopes struct {
	decls []declScopes // in source order, without overlaps
}

type declScopes struct {
	from, to token.Pos
	node     ast.Node
	once     sync.Once
	bindings *localBindings
}

// localBindings are the bindings of one top-level declaration.
type localBindings struct {
	spans map[string][]span // every below-package binding, type parameters included
	local map[string][]span // the same minus type parameters — they are declarations of the generic's own contract, not shadowable locals
	binds map[string][]LocalBinding
}

type span struct{ from, to token.Pos }

// LocalBinding is the syntactic binding visible at one use position.
// Type is the variable's declared type when one was written; Value is
// its matching rhs for a one-to-one inferred binding. TypeSpec is set
// for a local type declaration, TypeParam for a type parameter.
//
// A variable whose type comes from part of an expression has neither Type
// nor Value: Tuple is the single rhs of `a, b := f()` and Range the operand
// of `for k, v := range x`, with Index the position on the left. A type
// switch's variable has the clause's type as Type when the clause lists
// one, and otherwise the whole guard as Value.
type LocalBinding struct {
	Type      ast.Expr
	Value     ast.Expr
	Tuple     ast.Expr
	Range     ast.Expr
	Index     int
	TypeSpec  *ast.TypeSpec
	TypeParam bool
	from      token.Pos
	to        token.Pos
}

// NewLocalScopes returns the local bindings of f.
func NewLocalScopes(f *ast.File) *LocalScopes {
	s := &LocalScopes{decls: make([]declScopes, 0, len(f.Decls))}
	last := token.NoPos
	for _, d := range f.Decls {
		if d.Pos() < last || d.End() < d.Pos() {
			// Not the declarations of one parsed file: positions do not
			// tell them apart.
			return &LocalScopes{decls: []declScopes{{from: token.NoPos, to: maxPos, node: f}}}
		}
		last = d.End()
		s.decls = append(s.decls, declScopes{from: d.Pos(), to: last, node: d})
	}
	return s
}

const maxPos = token.Pos(^uint(0) >> 1)

// at returns the bindings of the declaration that contains pos, or nil.
func (s *LocalScopes) at(pos token.Pos) *localBindings {
	i := sort.Search(len(s.decls), func(i int) bool { return pos < s.decls[i].to })
	if i == len(s.decls) || pos < s.decls[i].from {
		return nil
	}
	d := &s.decls[i]
	d.once.Do(func() { d.bindings = collectLocalBindings(d.node) })
	return d.bindings
}

func collectLocalBindings(root ast.Node) *localBindings {
	s := &localBindings{spans: map[string][]span{}, local: map[string][]span{}, binds: map[string][]LocalBinding{}}
	// declared holds the names each block declares itself.
	declared := map[ast.Node]map[string]bool{}
	declare := func(block ast.Node, name string) (isNew bool) {
		if declared[block][name] {
			return false
		}
		if declared[block] == nil {
			declared[block] = map[string]bool{}
		}
		declared[block][name] = true
		return true
	}
	bind := func(name string, from, to token.Pos, b LocalBinding) {
		if name == "_" || to == token.NoPos {
			return
		}
		s.spans[name] = append(s.spans[name], span{from, to})
		s.local[name] = append(s.local[name], span{from, to})
		b.from, b.to = from, to
		s.binds[name] = append(s.binds[name], b)
	}
	bindParam := func(name string, from, to token.Pos) {
		if name != "_" && to != token.NoPos {
			s.spans[name] = append(s.spans[name], span{from, to})
			s.binds[name] = append(s.binds[name], LocalBinding{TypeParam: true, from: from, to: to})
		}
	}
	bindFields := func(fl *ast.FieldList, body *ast.BlockStmt) {
		if fl == nil || body == nil {
			return
		}
		for _, f := range fl.List {
			for _, n := range f.Names {
				declare(body, n.Name)
				bind(n.Name, body.Pos(), body.End(), LocalBinding{Type: f.Type})
			}
		}
	}
	var stack []ast.Node
	// scope is the innermost node on the stack that opens a scope, and
	// where it ends.
	scope := func() (ast.Node, token.Pos) {
		for i := len(stack) - 1; i >= 0; i-- {
			switch n := stack[i].(type) {
			case *ast.BlockStmt, *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt,
				*ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt,
				*ast.CaseClause, *ast.CommClause:
				return n, n.End()
			}
		}
		return nil, token.NoPos
	}
	ast.Inspect(root, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		switch x := n.(type) {
		case *ast.FuncDecl:
			for _, name := range RecvTypeParamNames(x.Recv) {
				bindParam(name, x.Pos(), x.End())
			}
			for _, name := range TypeParamNames(x.Type.TypeParams) {
				bindParam(name, x.Pos(), x.End())
			}
			bindFields(x.Recv, x.Body)
			bindFields(x.Type.Params, x.Body)
			bindFields(x.Type.Results, x.Body)
		case *ast.FuncLit:
			bindFields(x.Type.Params, x.Body)
			bindFields(x.Type.Results, x.Body)
		case *ast.TypeSpec:
			for _, name := range TypeParamNames(x.TypeParams) {
				bindParam(name, x.Pos(), x.End())
			}
		case *ast.AssignStmt:
			if x.Tok == token.DEFINE {
				oneToOne := len(x.Lhs) == len(x.Rhs)
				block, end := scope()
				for i, lhs := range x.Lhs {
					// A name the block already declares is assigned to and
					// keeps its type.
					if id, ok := lhs.(*ast.Ident); ok && declare(block, id.Name) {
						b := LocalBinding{}
						if oneToOne {
							b.Value = x.Rhs[i]
						} else if len(x.Rhs) == 1 {
							b.Tuple, b.Index = x.Rhs[0], i
						}
						bind(id.Name, x.End(), end, b)
					}
				}
			}
		case *ast.CaseClause:
			if len(x.List) != 1 || len(stack) < 2 {
				break
			}
			if id, ok := x.List[0].(*ast.Ident); ok && id.Name == "nil" {
				break // the variable keeps the operand's type
			}
			if sw, ok := stack[len(stack)-2].(*ast.TypeSwitchStmt); ok {
				if as, ok := sw.Assign.(*ast.AssignStmt); ok {
					if id, ok := as.Lhs[0].(*ast.Ident); ok {
						declare(x, id.Name)
						bind(id.Name, x.Colon, x.End(), LocalBinding{Type: x.List[0]})
					}
				}
			}
		case *ast.RangeStmt:
			if x.Tok == token.DEFINE {
				for i, e := range []ast.Expr{x.Key, x.Value} {
					if id, ok := e.(*ast.Ident); ok {
						bind(id.Name, x.Body.Pos(), x.Body.End(), LocalBinding{Range: x.X, Index: i})
					}
				}
			}
		case *ast.DeclStmt:
			if gd, ok := x.Decl.(*ast.GenDecl); ok {
				block, end := scope()
				for _, spec := range gd.Specs {
					switch sp := spec.(type) {
					case *ast.ValueSpec:
						oneToOne := len(sp.Names) == len(sp.Values)
						for i, id := range sp.Names {
							b := LocalBinding{Type: sp.Type}
							if oneToOne {
								b.Value = sp.Values[i]
							} else if len(sp.Values) == 1 {
								b.Tuple, b.Index = sp.Values[0], i
							}
							declare(block, id.Name)
							bind(id.Name, sp.End(), end, b)
						}
					case *ast.TypeSpec:
						bind(sp.Name.Name, sp.Name.Pos(), end, LocalBinding{TypeSpec: sp})
					}
				}
			}
		}
		stack = append(stack, n)
		return true
	})
	return s
}

// At reports whether a local binding of name is in scope at pos,
// type parameters included.
func (s *LocalScopes) At(name string, pos token.Pos) bool {
	b := s.at(pos)
	return b != nil && inSpans(b.spans[name], pos)
}

// AtLocal reports whether a non-type-parameter local binding of name is
// in scope at pos: the "is this name local here" question attribution
// asks, where a type parameter keeps its own answer instead.
func (s *LocalScopes) AtLocal(name string, pos token.Pos) bool {
	b := s.at(pos)
	return b != nil && inSpans(b.local[name], pos)
}

// BindingAt returns the innermost binding of name visible at pos.
func (s *LocalScopes) BindingAt(name string, pos token.Pos) (LocalBinding, bool) {
	var out LocalBinding
	d := s.at(pos)
	if d == nil {
		return out, false
	}
	found := false
	for _, b := range d.binds[name] {
		if b.from <= pos && pos < b.to && (!found || out.from < b.from) {
			out, found = b, true
		}
	}
	return out, found
}

func inSpans(spans []span, pos token.Pos) bool {
	for _, sp := range spans {
		if sp.from <= pos && pos < sp.to {
			return true
		}
	}
	return false
}
