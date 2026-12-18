package compile

import (
	"go/ast"
	"go/token"

	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/syntax"
)

type initMemberKind int

const (
	initMemberUnknown initMemberKind = iota
	initMemberNone
	initMemberField
	initMemberMethod
)

type initMember struct {
	kind  initMemberKind
	typ   ast.Expr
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

func (o *initTypeOracle) staticType(e ast.Expr, file *syntax.File) ast.Expr {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		if sc := o.scopeFor(file); sc != nil {
			if b, ok := sc.BindingAt(x.Name, x.Pos()); ok {
				if b.Type != nil {
					return b.Type
				}
				if b.Value != nil {
					return o.inferSimpleType(b.Value)
				}
				return nil
			}
		}
		if o.ix.Types[x.Name] != nil {
			return x
		}
		if d := o.ix.Vars[x.Name]; d != nil {
			if vs, ok := d.Spec.(*ast.ValueSpec); ok {
				if vs.Type != nil {
					return vs.Type
				}
				if len(vs.Values) == len(vs.Names) && d.NameIdx < len(vs.Values) {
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
	case *ast.StarExpr:
		return o.staticType(x.X, file)
	case *ast.SelectorExpr:
		if bt := o.staticType(x.X, file); bt != nil {
			if m := o.member(file, bt, x.Sel.Name, 8); m.kind == initMemberField {
				return m.typ
			}
		}
	case *ast.CallExpr:
		return o.conversionType(x)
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
	return o.member(file, bt, sel, 8)
}
