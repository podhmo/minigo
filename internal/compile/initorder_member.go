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

// initTypeRef is a type expression together with the lexical context that
// gives its identifiers meaning. Generic type arguments are kept as these
// references instead of rewriting the declaration AST: copying a struct or
// function type would eagerly walk fields and signatures unrelated to the
// selector being resolved.
type initTypeRef struct {
	Expr ast.Expr
	File *syntax.File
	Env  initTypeEnv
}

type initTypeEnv map[string]initTypeRef

func (o *initTypeOracle) structMemberEnv(file *syntax.File, st *ast.StructType, sel string, depth int, env initTypeEnv) initMember {
	if st == nil || st.Fields == nil {
		return initMember{kind: initMemberNone}
	}
	for _, f := range st.Fields.List {
		for _, n := range f.Names {
			if n.Name == sel {
				return initMember{kind: initMemberField, typ: initTypeRef{Expr: f.Type, File: file, Env: env}}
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
		m := o.memberEnv(file, f.Type, sel, depth-1, env, false)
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
	// Keep each argument in the instantiation site's context. In particular,
	// an argument written as the outer declaration's T remains that T until
	// the member walk reaches it through the inner declaration's binding.
	env2 := initTypeEnv{}
	for i, name := range names {
		env2[name] = initTypeRef{Expr: args[i], File: file, Env: env}
	}
	return o.memberEnv(tsfile, ts.Type, sel, depth-1, env2, skipDefinedMethods)
}

// memberEnv resolves sel on te just far enough to distinguish a field from
// a method. Depth zero members win over promotions; equal-depth ambiguous
// members are treated as absent because gc rejects that selector.
func (o *initTypeOracle) memberEnv(file *syntax.File, te ast.Expr, sel string, depth int, env initTypeEnv, skipDefinedMethods bool) initMember {
	return o.memberRef(initTypeRef{Expr: te, File: file, Env: env}, sel, depth, skipDefinedMethods)
}

func (o *initTypeOracle) memberRef(ref initTypeRef, sel string, depth int, skipDefinedMethods bool) initMember {
	if depth <= 0 || ref.Expr == nil {
		return initMember{kind: initMemberUnknown}
	}
	file := ref.File
	env := ref.Env
	switch x := ast.Unparen(ref.Expr).(type) {
	case *ast.StarExpr:
		return o.memberRef(initTypeRef{Expr: x.X, File: file, Env: env}, sel, depth-1, skipDefinedMethods)
	case *ast.IndexExpr:
		if m := o.instantiatedMember(file, x.X, []ast.Expr{x.Index}, sel, depth, env, skipDefinedMethods); m.kind != initMemberUnknown {
			return m
		}
		return o.memberRef(initTypeRef{Expr: x.X, File: file, Env: env}, sel, depth-1, skipDefinedMethods)
	case *ast.IndexListExpr:
		if m := o.instantiatedMember(file, x.X, x.Indices, sel, depth, env, skipDefinedMethods); m.kind != initMemberUnknown {
			return m
		}
		return o.memberRef(initTypeRef{Expr: x.X, File: file, Env: env}, sel, depth-1, skipDefinedMethods)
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
		if r, ok := env[x.Name]; ok {
			// A type-parameter binding is substitution bookkeeping, not a
			// promoted member or another type declaration. Following it must
			// not consume the bounded member-search depth.
			return o.memberRef(r, sel, depth, skipDefinedMethods)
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
		next := initTypeRef{Expr: ts.Type, File: tsfile}
		if ts.Assign.IsValid() {
			return o.memberRef(next, sel, depth-1, skipDefinedMethods)
		}
		if st, ok := ast.Unparen(ts.Type).(*ast.StructType); ok {
			return o.structMemberEnv(tsfile, st, sel, depth-1, nil)
		}
		if it, ok := ast.Unparen(ts.Type).(*ast.InterfaceType); ok {
			return o.memberRef(initTypeRef{Expr: it, File: tsfile}, sel, depth-1, skipDefinedMethods)
		}
		// A defined type does not inherit methods declared on the type
		// in its underlying chain, but the underlying struct shape still
		// promotes members of that shape's own embedded fields.
		return o.memberRef(next, sel, depth-1, true)
	}
	return initMember{kind: initMemberUnknown}
}
