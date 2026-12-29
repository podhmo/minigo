package syntax

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestLocalScopes pins which uses of the name x see a local binding.
// Every selector in src is a probe: x.Loc's x must be local, x.Imp's the
// import.
func TestLocalScopes(t *testing.T) {
	src := `package p

import x "strings"

type T[P any] struct{}

func (r T[x]) M() { _ = x.Loc } // a receiver type parameter

func Sig(x int) x.Imp { return x.Loc } // the result type is outside the body

func Def() {
	x := x.Imp() // the RHS is evaluated before x is in scope
	_ = x.Loc
	{
		var x = x.Loc // the outer local x
		_ = x.Loc
	}
	_ = x.Loc
}

func Var() {
	var x = x.Imp // like :=, a var is in scope after its spec
	_ = x.Loc
}

func Clauses(ch chan int, v any) {
	if x := 1; x.Loc {
	} else {
		_ = x.Loc
	}
	_ = x.Imp
	for x := 0; x.Loc; {
	}
	switch x := v.(type) {
	case int:
		_ = x.Loc
	}
	select {
	case x := <-ch:
		_ = x.Loc
	default:
		_ = x.Imp
	}
	for _, x := range []int{} {
		_ = x.Loc
	}
	_ = x.Imp
}

func Lit() {
	f := func(x int) int { return x.Loc }
	_ = f
	_ = x.Imp
}

func Gen[x any]() { _ = x.Loc }

func Typ() {
	type x struct{ next *x }
	_ = x.Loc
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	ls := NewLocalScopes(f)
	var want, got []string
	ast.Inspect(f, func(n ast.Node) bool {
		se, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := se.X.(*ast.Ident)
		if !ok || id.Name != "x" {
			return true
		}
		line := fset.Position(id.Pos()).Line
		label := func(local bool) string {
			if local {
				return fmt.Sprintf("%d %s: local", line, se.Sel.Name)
			}
			return fmt.Sprintf("%d %s: import", line, se.Sel.Name)
		}
		want = append(want, label(se.Sel.Name == "Loc"))
		got = append(got, label(ls.At(id.Name, id.Pos())))
		return true
	})
	if len(want) == 0 {
		t.Fatal("no probes")
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("scopes (-want +got):\n%s", diff)
	}
}

// TestBindingAtReassigned: := declares only the names its block does not
// have yet, so the binding of the others stays the first one.
func TestBindingAtReassigned(t *testing.T) {
	src := `package p

func f(a A) {
	var b B
	a, b, c := g()
	_ = "same block"
	if a, d := g(); d {
		_ = "inner block"
	}
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	s := NewLocalScopes(f)
	got := map[string][]string{}
	ast.Inspect(f, func(n ast.Node) bool {
		if lit, ok := n.(*ast.BasicLit); ok {
			for _, name := range []string{"a", "b", "c", "d"} {
				b, ok := s.BindingAt(name, lit.Pos())
				from := "none"
				switch typ, isIdent := b.Type.(*ast.Ident); {
				case isIdent:
					from = typ.Name
				case ok:
					from = "g()"
				}
				got[lit.Value] = append(got[lit.Value], from)
			}
		}
		return true
	})
	want := map[string][]string{
		`"same block"`:  {"A", "B", "g()", "none"},
		`"inner block"`: {"g()", "B", "g()", "g()"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("bindings mismatch (-want +got):\n%s", diff)
	}
}

// TestLocalScopesScanOnDemand pins that a question about one declaration
// does not scan the others of the file.
func TestLocalScopesScanOnDemand(t *testing.T) {
	src := `package p

import "x"

func f() { x := 1; _ = x }

func g() { x := 2; _ = x }

var _ = func() { x := 3; _ = x }
`
	f, err := parser.ParseFile(token.NewFileSet(), "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	s := NewLocalScopes(f)
	scanned := func() (out []bool) {
		for i := range s.decls {
			out = append(out, s.decls[i].bindings != nil)
		}
		return out
	}
	if s.At("x", f.Name.Pos()) || s.At("x", f.FileEnd) {
		t.Error("x is local outside every declaration")
	}
	if diff := cmp.Diff([]bool{false, false, false, false}, scanned()); diff != "" {
		t.Errorf("scanned before use (-want +got):\n%s", diff)
	}
	if !s.At("x", f.Decls[2].End()-1) {
		t.Error("x is not local at the end of g")
	}
	if diff := cmp.Diff([]bool{false, false, true, false}, scanned()); diff != "" {
		t.Errorf("scanned for g (-want +got):\n%s", diff)
	}
}

// TestLocalScopesUnorderedDecls pins the answers for a file put together
// from declarations that are not in source order.
func TestLocalScopesUnorderedDecls(t *testing.T) {
	src := `package p

func f() { x := 1; _ = x }

func g() { y := 2; _ = y }
`
	f, err := parser.ParseFile(token.NewFileSet(), "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.Decls[0], f.Decls[1] = f.Decls[1], f.Decls[0]
	s := NewLocalScopes(f)
	inG, inF := f.Decls[0].End()-1, f.Decls[1].End()-1
	got := []bool{s.At("x", inF), s.At("y", inF), s.At("x", inG), s.At("y", inG)}
	if diff := cmp.Diff([]bool{true, false, false, true}, got); diff != "" {
		t.Errorf("x and y in f, then in g (-want +got):\n%s", diff)
	}
}
