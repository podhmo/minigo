package compile

import (
	"go/ast"
	"go/token"
	"testing"

	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/syntax"
)

func TestInitTypeOracleKeepsGenericFieldAST(t *testing.T) {
	fset := token.NewFileSet()
	parse := func(name, src string) *syntax.File {
		t.Helper()
		f, err := syntax.ParseFile(fset, name, []byte(src))
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		return f
	}
	typesFile := parse("types.go", `package p

type Item struct{}
func (Item) Read() int { return 1 }

type Box[T any] struct{ Value struct{ Used T; Unused []T } }
type Outer[T any] struct{ Box[T] }
`)
	useFile := parse("main.go", `package p

var v = Outer[Item]{}
`)
	files := []*syntax.File{typesFile, useFile}
	ix, err := index.Build(files)
	if err != nil {
		t.Fatalf("index: %v", err)
	}
	scopes := map[*syntax.File]*syntax.LocalScopes{}
	oracle := newInitTypeOracle(ix, func(f *syntax.File) *syntax.LocalScopes {
		sc := scopes[f]
		if sc == nil {
			sc = syntax.NewLocalScopes(f.AST)
			scopes[f] = sc
		}
		return sc
	}, func(e ast.Expr, depth int) bool {
		id, ok := ast.Unparen(e).(*ast.Ident)
		return ok && (ix.Types[id.Name] != nil || runtime.BasicTypedef(id.Name) != nil)
	})

	boxTS := ix.Types["Box"].Decl.Spec.(*ast.TypeSpec)
	boxST := ast.Unparen(boxTS.Type).(*ast.StructType)
	var wantValue ast.Expr
	for _, f := range boxST.Fields.List {
		if len(f.Names) == 1 && f.Names[0].Name == "Value" {
			wantValue = f.Type
		}
	}
	if wantValue == nil {
		t.Fatal("fixture missing Box.Value")
	}

	vd := ix.Vars["v"]
	vs := vd.Spec.(*ast.ValueSpec)
	m := oracle.selectorMember(useFile, vs.Values[vd.NameIdx], "Value")
	if m.kind != initMemberField {
		t.Fatalf("Value member kind = %v, want field", m.kind)
	}
	if m.typ.Expr != wantValue {
		t.Fatalf("Value type expression was rebuilt: got %#v, want original %#v", m.typ.Expr, wantValue)
	}
	if m.typ.File != typesFile {
		t.Fatalf("Value type file = %v, want %v", m.typ.File, typesFile)
	}

	used := oracle.memberRef(m.typ, "Used", 8, false)
	if used.kind != initMemberField {
		t.Fatalf("Used member kind = %v, want field", used.kind)
	}
	read := oracle.memberRef(used.typ, "Read", 8, false)
	if read.kind != initMemberMethod || read.decl == nil {
		t.Fatalf("Used T did not resolve to Item.Read: %+v", read)
	}
}
