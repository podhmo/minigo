package compile

import (
	"go/ast"
	"go/token"

	"github.com/podhmo/minigo/index"
	"github.com/podhmo/minigo/syntax"
)

type initTypeBinding struct {
	from, to token.Pos
	typ      ast.Expr
}

// initLocalTypes records the type expressions of simple local variable
// bindings. It exists for initialization-order dependency scanning only:
// nil means unknown, and unknown stays conservative rather than guessing.
type initLocalTypes struct {
	binds map[string][]initTypeBinding
}

func newInitLocalTypes(f *ast.File, infer func(ast.Expr) ast.Expr) *initLocalTypes {
	s := &initLocalTypes{binds: map[string][]initTypeBinding{}}
	bind := func(name string, typ ast.Expr, from, to token.Pos) {
		if name != "_" && typ != nil && to != token.NoPos {
			s.binds[name] = append(s.binds[name], initTypeBinding{from: from, to: to, typ: typ})
		}
	}
	bindFields := func(fl *ast.FieldList, body *ast.BlockStmt) {
		if fl == nil || body == nil {
			return
		}
		for _, f := range fl.List {
			for _, n := range f.Names {
				bind(n.Name, f.Type, body.Pos(), body.End())
			}
		}
	}
	var stack []ast.Node
	scopeEnd := func() token.Pos {
		for i := len(stack) - 1; i >= 0; i-- {
			switch n := stack[i].(type) {
			case *ast.BlockStmt, *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt,
				*ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt,
				*ast.CaseClause, *ast.CommClause:
				return n.End()
			}
		}
		return token.NoPos
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		switch x := n.(type) {
		case *ast.FuncDecl:
			bindFields(x.Recv, x.Body)
			bindFields(x.Type.Params, x.Body)
			bindFields(x.Type.Results, x.Body)
		case *ast.FuncLit:
			bindFields(x.Type.Params, x.Body)
			bindFields(x.Type.Results, x.Body)
		case *ast.AssignStmt:
			if x.Tok == token.DEFINE {
				for i, lhs := range x.Lhs {
					id, ok := lhs.(*ast.Ident)
					if !ok || i >= len(x.Rhs) {
						continue
					}
					bind(id.Name, infer(x.Rhs[i]), x.End(), scopeEnd())
				}
			}
		case *ast.DeclStmt:
			if gd, ok := x.Decl.(*ast.GenDecl); ok {
				end := scopeEnd()
				for _, spec := range gd.Specs {
					if sp, ok := spec.(*ast.ValueSpec); ok {
						for i, id := range sp.Names {
							typ := sp.Type
							if typ == nil && i < len(sp.Values) {
								typ = infer(sp.Values[i])
							}
							bind(id.Name, typ, sp.End(), end)
						}
					}
				}
			}
		}
		stack = append(stack, n)
		return true
	})
	return s
}

func (s *initLocalTypes) At(name string, pos token.Pos) ast.Expr {
	var typ ast.Expr
	best := token.NoPos
	for _, b := range s.binds[name] {
		if b.from <= pos && pos < b.to && (typ == nil || best < b.from) {
			typ, best = b.typ, b.from
		}
	}
	return typ
}

type initTypeOracle struct {
	ix           *index.Index
	localAt      func(*syntax.File, string, token.Pos) bool
	typeExprName func(ast.Expr, int) bool
	localTypes   map[*syntax.File]*initLocalTypes
}

func newInitTypeOracle(ix *index.Index, localAt func(*syntax.File, string, token.Pos) bool, typeExprName func(ast.Expr, int) bool) *initTypeOracle {
	return &initTypeOracle{ix: ix, localAt: localAt, typeExprName: typeExprName, localTypes: map[*syntax.File]*initLocalTypes{}}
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
		fun := ast.Unparen(x.Fun)
		if o.typeExprName(fun, 0) {
			return fun
		}
	}
	return nil
}

func (o *initTypeOracle) localTypeAt(file *syntax.File, name string, pos token.Pos) ast.Expr {
	if file == nil || file.AST == nil {
		return nil
	}
	lt := o.localTypes[file]
	if lt == nil {
		lt = newInitLocalTypes(file.AST, o.inferSimpleType)
		o.localTypes[file] = lt
	}
	return lt.At(name, pos)
}

func (o *initTypeOracle) staticType(e ast.Expr, file *syntax.File) ast.Expr {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		if o.localAt(file, x.Name, x.Pos()) {
			return o.localTypeAt(file, x.Name, x.Pos())
		}
		if d := o.ix.Vars[x.Name]; d != nil {
			if vs, ok := d.Spec.(*ast.ValueSpec); ok {
				if vs.Type != nil {
					return vs.Type
				}
				if d.NameIdx < len(vs.Values) {
					return o.inferSimpleType(vs.Values[d.NameIdx])
				}
			}
		}
	case *ast.CompositeLit:
		return x.Type
	case *ast.UnaryExpr:
		if x.Op == token.AND {
			return o.staticType(x.X, file)
		}
	case *ast.CallExpr:
		fun := ast.Unparen(x.Fun)
		if o.typeExprName(fun, 0) {
			return fun
		}
	}
	return nil
}

func (o *initTypeOracle) isField(file *syntax.File, recv ast.Expr, sel string) bool {
	bt := o.staticType(recv, file)
	if bt == nil {
		return false
	}
	_, ok := initFieldType(o.ix, bt, sel, 8)
	return ok
}

// initFieldType reports the declared type of a struct field when te is a
// source-indexed struct type that certainly has that field. Unknown imported,
// local, generic, or non-struct shapes report false and stay conservative.
func initFieldType(ix *index.Index, te ast.Expr, sel string, depth int) (ast.Expr, bool) {
	if depth <= 0 || te == nil {
		return nil, false
	}
	switch x := ast.Unparen(te).(type) {
	case *ast.StarExpr:
		return initFieldType(ix, x.X, sel, depth-1)
	case *ast.Ident:
		ts := ix.TypeSpec(x.Name)
		if ts == nil {
			return nil, false
		}
		return initFieldType(ix, ts.Type, sel, depth-1)
	case *ast.StructType:
		if x.Fields == nil {
			return nil, false
		}
		for _, f := range x.Fields.List {
			for _, n := range f.Names {
				if n.Name == sel {
					return f.Type, true
				}
			}
		}
		for _, f := range x.Fields.List {
			if len(f.Names) == 0 {
				if typ, ok := initFieldType(ix, f.Type, sel, depth-1); ok {
					return typ, true
				}
			}
		}
	}
	return nil, false
}
