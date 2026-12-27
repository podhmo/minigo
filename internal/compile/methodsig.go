package compile

import (
	"go/ast"

	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/semantics"
	"github.com/podhmo/minigo/syntax"
)

// sigScope is where a type expression was spelled: the package and the file
// its names resolve in. A nil file is the scope of the code being compiled,
// where a local type may hide one of the package.
type sigScope struct {
	pkg  *runtime.Package
	file *syntax.File
}

// methodFuncTyp is the signature of the method that te.name selects, for a
// method of an interface type and for one promoted from an embedded field too.
// The file is the one the signature's names resolve in, and nil when they
// resolve in the caller's scope. It is nil when the method is not known: the
// type is generic or bound to the host, or its package is not indexed yet.
func (c *compiler) methodFuncTyp(te ast.Expr, file *syntax.File, name string) (*ast.FuncType, *syntax.File) {
	if c.pkg == nil || te == nil {
		return nil, nil
	}
	type node struct {
		te ast.Expr
		at sigScope
	}
	seen := map[*ast.TypeSpec]bool{}
	level := []node{{te, sigScope{c.pkg, file}}}
	for depth := 0; len(level) > 0 && depth < 8; depth++ {
		var sig *ast.FuncType
		var sigAt sigScope
		found := 0
		var next []node
		for _, n := range level {
			m := c.typMembers(n.te, n.at, name, seen)
			switch {
			case m.opaque:
				// the method may be one of this type
				return nil, nil
			case m.field:
				return nil, nil
			case m.sig != nil:
				sig, sigAt = m.sig, m.at
				found++
			}
			for _, e := range m.embeds {
				next = append(next, node{e, m.at})
			}
		}
		if found > 1 {
			return nil, nil // ambiguous
		}
		if sig != nil {
			if sigAt.pkg == c.pkg {
				return sig, sigAt.file
			}
			ft, _ := c.scopeSpecType(sigAt.pkg, sigAt.file, sig).(*ast.FuncType)
			return ft, nil
		}
		level = next
	}
	return nil, nil
}

// typMembers is what one type says about the member name.
type typMembers struct {
	sig    *ast.FuncType // the method's signature
	field  bool          // name is a field
	opaque bool          // the type is not known
	embeds []ast.Expr    // the types whose members it promotes
	at     sigScope      // where sig and embeds are spelled
}

func (c *compiler) typMembers(te ast.Expr, at sigScope, name string, seen map[*ast.TypeSpec]bool) typMembers {
	te = ast.Unparen(te)
	if s, ok := te.(*ast.StarExpr); ok {
		te = ast.Unparen(s.X)
	}
	methods := true // those declared on te; not on the types it is defined by
	for range 8 {
		var spec *ast.TypeSpec
		switch t := te.(type) {
		case *ast.Ident:
			if at.file == nil && at.pkg == c.pkg && t.NamePos.IsValid() {
				if _, captured := c.fs.upmap[t.Name]; captured {
					return typMembers{opaque: true}
				}
				if b := c.fs.lookupBinding(t.Name); b != nil {
					if !b.typeDecl || b.tspec == nil {
						return typMembers{opaque: true}
					}
					spec = b.tspec // a local type has no methods of its own
					break
				}
				if _, bound := c.binds[t.Name]; bound {
					return typMembers{opaque: true}
				}
			}
			if at.pkg.Index == nil {
				return typMembers{opaque: true}
			}
			tdi := runtime.ConcreteIndex(at.pkg.Index).Types[t.Name]
			if tdi == nil {
				return typMembers{opaque: !predeclaredTypeNames[t.Name] || t.Name == "error"}
			}
			if methods {
				if m := tdi.Methods[name]; m != nil {
					return typMembers{sig: m.Func.Type, at: sigScope{at.pkg, m.File}}
				}
			}
			if tdi.Decl == nil {
				return typMembers{opaque: true}
			}
			spec, _ = tdi.Decl.Spec.(*ast.TypeSpec)
			at = sigScope{at.pkg, tdi.Decl.File}
		case *ast.SelectorExpr:
			id, ok := t.X.(*ast.Ident)
			if !ok {
				return typMembers{opaque: true}
			}
			var ref *runtime.ImportRef
			if at.pkg == c.pkg && at.file == nil {
				ref, _, ok = c.selTypRef(t)
			} else {
				ref, ok = c.pkgImportRef(at.pkg, at.file, id.Name)
			}
			if !ok {
				return typMembers{opaque: true}
			}
			res := c.askIndexed(ref)
			if res.Kind != semantics.Found || res.Val.Index == nil {
				return typMembers{opaque: true}
			}
			// the file is any but nil: a package type is no local one
			te, at = t.Sel, sigScope{res.Val, at.file}
			tdi := runtime.ConcreteIndex(res.Val.Index).Types[t.Sel.Name]
			if tdi == nil || tdi.Decl == nil {
				return typMembers{opaque: true}
			}
			at.file = tdi.Decl.File
			continue
		case *ast.InterfaceType:
			m := typMembers{at: at}
			for _, f := range t.Methods.List {
				if len(f.Names) == 0 {
					m.embeds = append(m.embeds, f.Type)
					continue
				}
				if f.Names[0].Name == name {
					m.sig, _ = f.Type.(*ast.FuncType)
				}
			}
			return m
		case *ast.StructType:
			m := typMembers{at: at}
			for _, f := range t.Fields.List {
				if len(f.Names) == 0 {
					if embeddedName(f.Type) == name {
						m.field = true
					}
					m.embeds = append(m.embeds, f.Type)
				}
				for _, n := range f.Names {
					m.field = m.field || n.Name == name
				}
			}
			return m
		case *ast.ArrayType, *ast.MapType, *ast.ChanType, *ast.FuncType:
			return typMembers{}
		default:
			return typMembers{opaque: true} // a generic type
		}
		if spec == nil || spec.TypeParams != nil {
			return typMembers{opaque: true}
		}
		if seen[spec] {
			return typMembers{}
		}
		seen[spec] = true
		te = ast.Unparen(spec.Type)
		if spec.Assign.IsValid() {
			if s, ok := te.(*ast.StarExpr); ok {
				te = ast.Unparen(s.X)
			}
		} else {
			methods = false
		}
	}
	return typMembers{opaque: true}
}
