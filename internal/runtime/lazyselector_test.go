package runtime

import (
	"go/ast"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/syntax"
)

func TestSelectorLoadsOnlyTarget(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		spell      func(ast.Expr, *TypeDef) string
	}{{"display", "target.T", TypGoSpelling}, {"reflect", "example.org/target.T", TypReflectSpelling}} {
		t.Run(tc.name, func(t *testing.T) {
			var loads []string
			f := &syntax.File{}
			p := &Package{}
			p.Imports = map[*syntax.File][]*ImportRef{}
			p.Scopes = map[*syntax.File]map[string]*ImportRef{f: {}}
			for _, a := range []string{"before", "target", "after"} {
				path := "example.org/" + a
				f.Imports = append(f.Imports, &syntax.Import{Alias: a, Path: path})
				r := &ImportRef{Path: path, Alias: a, Load: func(path string) (*Package, error) {
					loads = append(loads, path)
					return &Package{Path: path, Name: a}, nil
				}}
				p.Imports[f] = append(p.Imports[f], r)
				p.Scopes[f][a] = r
			}
			e := &ast.SelectorExpr{X: ast.NewIdent("target"), Sel: ast.NewIdent("T")}
			got := tc.spell(e, &TypeDef{File: f, Pkg: p})
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Error(diff)
			}
			if diff := cmp.Diff([]string{"example.org/target"}, loads); diff != "" {
				t.Error(diff)
			}
		})
	}
}
