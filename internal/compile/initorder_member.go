package compile

import (
	"go/ast"

	"github.com/podhmo/minigo/syntax"
)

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

type initTypeEnv map[string]ast.Expr

func substInitFieldList(fl *ast.FieldList, env initTypeEnv, depth int) *ast.FieldList {
	if fl == nil {
		return nil
	}
	out := &ast.FieldList{Opening: fl.Opening, Closing: fl.Closing}
	for _, f := range fl.List {
		nf := *f
		nf.Type = substInitType(f.Type, env, depth+1)
		out.List = append(out.List, &nf)
	}
	return out
}

// substInitType replaces type parameters in te syntactically, without
// mutating the declaration AST. It is intentionally small — enough for
// the initialization oracle's field/method questions, not a general
// type checker.
func substInitType(te ast.Expr, env initTypeEnv, depth int) ast.Expr {
	if te == nil || len(env) == 0 || depth > 16 {
		return te
	}
	switch x := ast.Unparen(te).(type) {
	case *ast.Ident:
		if r, ok := env[x.Name]; ok {
			return r
		}
	case *ast.StarExpr:
		return &ast.StarExpr{Star: x.Star, X: substInitType(x.X, env, depth+1)}
	case *ast.IndexExpr:
		return &ast.IndexExpr{X: substInitType(x.X, env, depth+1), Lbrack: x.Lbrack, Index: substInitType(x.Index, env, depth+1), Rbrack: x.Rbrack}
	case *ast.IndexListExpr:
		out := &ast.IndexListExpr{X: substInitType(x.X, env, depth+1), Lbrack: x.Lbrack, Rbrack: x.Rbrack}
		for _, a := range x.Indices {
			out.Indices = append(out.Indices, substInitType(a, env, depth+1))
		}
		return out
	case *ast.ArrayType:
		return &ast.ArrayType{Lbrack: x.Lbrack, Len: x.Len, Elt: substInitType(x.Elt, env, depth+1)}
	case *ast.MapType:
		return &ast.MapType{Map: x.Map, Key: substInitType(x.Key, env, depth+1), Value: substInitType(x.Value, env, depth+1)}
	case *ast.ChanType:
		return &ast.ChanType{Begin: x.Begin, Arrow: x.Arrow, Dir: x.Dir, Value: substInitType(x.Value, env, depth+1)}
	case *ast.Ellipsis:
		return &ast.Ellipsis{Ellipsis: x.Ellipsis, Elt: substInitType(x.Elt, env, depth+1)}
	case *ast.StructType:
		return &ast.StructType{Struct: x.Struct, Fields: substInitFieldList(x.Fields, env, depth+1), Incomplete: x.Incomplete}
	case *ast.InterfaceType:
		return &ast.InterfaceType{Interface: x.Interface, Methods: substInitFieldList(x.Methods, env, depth+1), Incomplete: x.Incomplete}
	case *ast.FuncType:
		return &ast.FuncType{Func: x.Func, TypeParams: x.TypeParams, Params: substInitFieldList(x.Params, env, depth+1), Results: substInitFieldList(x.Results, env, depth+1)}
	case *ast.ParenExpr:
		return &ast.ParenExpr{Lparen: x.Lparen, X: substInitType(x.X, env, depth+1), Rparen: x.Rparen}
	}
	return te
}

func (o *initTypeOracle) structMemberEnv(file *syntax.File, st *ast.StructType, sel string, depth int, env initTypeEnv) initMember {
	if st == nil || st.Fields == nil {
		return initMember{kind: initMemberNone}
	}
	for _, f := range st.Fields.List {
		for _, n := range f.Names {
			if n.Name == sel {
				return initMember{kind: initMemberField, typ: substInitType(f.Type, env, 0)}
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
		m := o.memberEnv(file, substInitType(f.Type, env, 0), sel, depth-1, env, false)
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
	// The arguments are type expressions at the instantiation site, but the
	// bindings themselves belong only to this type declaration.
	env2 := initTypeEnv{}
	for i, name := range names {
		env2[name] = substInitType(args[i], env, 0)
	}
	return o.memberEnv(tsfile, ts.Type, sel, depth-1, env2, skipDefinedMethods)
}

// member resolves sel on te just far enough to distinguish a field from
// a method. Depth zero members win over promotions; equal-depth ambiguous
// members are treated as absent because gc rejects that selector.
func (o *initTypeOracle) member(file *syntax.File, te ast.Expr, sel string, depth int) initMember {
	return o.memberEnv(file, te, sel, depth, nil, false)
}

func (o *initTypeOracle) memberEnv(file *syntax.File, te ast.Expr, sel string, depth int, env initTypeEnv, skipDefinedMethods bool) initMember {
	if depth <= 0 || te == nil {
		return initMember{kind: initMemberUnknown}
	}
	switch x := ast.Unparen(te).(type) {
	case *ast.StarExpr:
		return o.memberEnv(file, x.X, sel, depth-1, env, skipDefinedMethods)
	case *ast.IndexExpr:
		if m := o.instantiatedMember(file, x.X, []ast.Expr{x.Index}, sel, depth, env, skipDefinedMethods); m.kind != initMemberUnknown {
			return m
		}
		return o.memberEnv(file, x.X, sel, depth-1, env, skipDefinedMethods)
	case *ast.IndexListExpr:
		if m := o.instantiatedMember(file, x.X, x.Indices, sel, depth, env, skipDefinedMethods); m.kind != initMemberUnknown {
			return m
		}
		return o.memberEnv(file, x.X, sel, depth-1, env, skipDefinedMethods)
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
		if r, ok := env[x.Name]; ok && r != x {
			return o.memberEnv(file, r, sel, depth-1, nil, skipDefinedMethods)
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
		if ts.Assign.IsValid() {
			return o.memberEnv(tsfile, ts.Type, sel, depth-1, nil, skipDefinedMethods)
		}
		if st, ok := ast.Unparen(ts.Type).(*ast.StructType); ok {
			return o.structMemberEnv(tsfile, st, sel, depth-1, nil)
		}
		if it, ok := ast.Unparen(ts.Type).(*ast.InterfaceType); ok {
			return o.memberEnv(tsfile, it, sel, depth-1, nil, skipDefinedMethods)
		}
		// A defined type does not inherit methods declared on the type
		// in its underlying chain, but the underlying struct shape still
		// promotes members of that shape's own embedded fields.
		return o.memberEnv(tsfile, ts.Type, sel, depth-1, nil, true)
	}
	return initMember{kind: initMemberUnknown}
}
