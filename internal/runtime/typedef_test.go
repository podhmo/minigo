package runtime

import (
	"go/ast"
	"go/parser"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func typeExpr(t *testing.T, s string) ast.Expr {
	t.Helper()
	e, err := parser.ParseExpr(s)
	if err != nil {
		t.Fatalf("ParseExpr(%q): %v", s, err)
	}
	return e
}

func TestTypIdentical(t *testing.T) {
	pkg := &Package{Path: "example.com/p"}
	other := &Package{Path: "example.com/q"}
	td := func(name string) *TypeDef { return &TypeDef{Name: name, Pkg: pkg, Kind: KindNamedBasic} }
	anon := func(s string) *TypeDef {
		return &TypeDef{Kind: KindSlice, Anon: typeExpr(t, s)}
	}

	tests := []struct {
		name string
		a, b *TypeDef
		want bool
	}{
		{"same object", td("T"), td("T"), true},
		{"named same name+pkg", td("T"), &TypeDef{Name: "T", Pkg: pkg, Kind: KindNamedBasic}, true},
		{"named different name", td("T"), td("U"), false},
		{"named different pkg", td("T"), &TypeDef{Name: "T", Pkg: other, Kind: KindNamedBasic}, false},
		{"alias folds byte", &TypeDef{Name: "byte", Kind: KindNamedBasic}, &TypeDef{Name: "uint8", Kind: KindNamedBasic}, true},
		{"nil", nil, td("T"), false},
		{"anon []int vs []int", anon("[]int"), anon("[]int"), true},
		{"anon []byte vs []uint8", anon("[]byte"), anon("[]uint8"), true},
		{"anon []int vs []string", anon("[]int"), anon("[]string"), false},
		{"anon []int vs [3]int", anon("[]int"), anon("[3]int"), false},
		{"anon struct field types differ", anon("struct{X int}"), anon("struct{X any}"), false},
		{"anon struct field names differ", anon("struct{X int}"), anon("struct{Y int}"), false},
		{"anon struct same shape", anon("struct{X int}"), anon("struct{X int}"), true},
		{"anon vs named", anon("[]int"), td("T"), false},
	}
	for _, tt := range tests {
		if tt.name == "same object" {
			if !TypIdentical(tt.a, tt.a) {
				t.Errorf("same object: want true")
			}
			continue
		}
		if got := TypIdentical(tt.a, tt.b); got != tt.want {
			t.Errorf("%s: TypIdentical = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestSigTypEqParen(t *testing.T) {
	// Parenthesized types in signatures spell the same type as bare
	// ones, at any depth: `((*T))` is `*T`. gofmt strips redundant
	// parens in source, so the cases are parsed from strings.
	pkg := &Package{Path: "example.com/p"}
	fn := func(s string) *TypeDef {
		return &TypeDef{Kind: KindFunc, Anon: typeExpr(t, s), Pkg: pkg}
	}
	tests := []struct {
		name string
		a, b string
		want bool
	}{
		{"paren pointer", "func(*int)", "func((*int))", true},
		{"nested paren pointer", "func(*int)", "func(((*int)))", true},
		{"paren basic", "func(int)", "func((int))", true},
		{"pointer vs int", "func(*int)", "func(int)", false},
		{"nested paren vs int", "func(((*int)))", "func((int))", false},
	}
	for _, tt := range tests {
		if diff := cmp.Diff(tt.want, SigTypEq(fn(tt.a), fn(tt.b), nil)); diff != "" {
			t.Errorf("%s: SigTypEq(%s, %s) mismatch (-want +got):\n%s", tt.name, tt.a, tt.b, diff)
		}
	}
}

func TestTypIdenticalStrict(t *testing.T) {
	pkg := &Package{Path: "example.com/p"}
	anon := func(s string) *TypeDef {
		return &TypeDef{Kind: KindStruct, Anon: typeExpr(t, s)}
	}

	// two `type T` decls are distinct types even in the same package —
	// unlike TypIdentical, strict identity compares the declaration.
	decl := func() *TypeDef {
		return &TypeDef{Name: "T", Pkg: pkg, Kind: KindNamedBasic, Spec: &ast.TypeSpec{Name: ast.NewIdent("T"), Type: ast.NewIdent("int")}}
	}
	a, b := decl(), decl()
	if TypIdenticalStrict(a, b) {
		t.Error("re-declared named typedefs must not compare strictly identical")
	}
	if !TypIdenticalStrict(a, a) {
		t.Error("same decl object must compare strictly identical")
	}
	// anonymous typedefs compare by underlying spelling.
	if !TypIdenticalStrict(anon("struct{X int}"), anon("struct{X int}")) {
		t.Error("same-shape anonymous structs should be strictly identical")
	}
	if TypIdenticalStrict(anon("struct{X int}"), anon("struct{X string}")) {
		t.Error("different field types must not be strictly identical")
	}
}

func TestTypSpellingQualifiesPackage(t *testing.T) {
	p := &Package{Path: "example.com/p"}
	e := typeExpr(t, "[]Foo")
	got := TypSpelling(e, &TypeDef{Pkg: p, Kind: KindSlice})
	if got != "[]example.com/p.Foo" {
		t.Fatalf("TypSpelling = %q", got)
	}
	// a typedef without a package context spells unqualified.
	if got := TypSpelling(e, nil); got != "[]Foo" {
		t.Fatalf("nil ctx TypSpelling = %q", got)
	}
}

func TestSigMemo(t *testing.T) {
	pkg := &Package{Path: "example.com/p"}
	fn := func(sig string) *Function {
		ft := typeExpr(t, sig).(*ast.FuncType)
		return &Function{Decl: &ast.FuncDecl{Type: ft}, Pkg: pkg}
	}
	req := fn("func() int")
	same := fn("func() int")
	diff := fn("func() float64")

	var memo SigMemo
	var nilMemo *SigMemo
	var got []bool
	for range 2 { // the second round answers from the memo
		got = append(got,
			memo.Identical(req, same, nil),
			memo.Identical(req, diff, nil),
			nilMemo.Identical(req, diff, nil),
			memo.Identical(req, nil, nil), // a shim without decl satisfies by name
		)
	}
	want := []bool{true, false, false, true, true, false, false, true}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("SigMemo.Identical mismatch (-want +got):\n%s", diff)
	}
	n := 0
	memo.m.Range(func(any, any) bool { n++; return true })
	if diff := cmp.Diff(2, n); diff != "" {
		t.Errorf("memo entries (-want +got):\n%s", diff)
	}
}

func TestDeclFuncSigMemoizesMethodSignature(t *testing.T) {
	ft := typeExpr(t, "func(int) string").(*ast.FuncType)
	fn := &Function{Decl: &ast.FuncDecl{
		Recv: &ast.FieldList{List: []*ast.Field{{Type: ast.NewIdent("T")}}},
		Type: ft,
	}}
	first := declFuncSig(fn)
	second := declFuncSig(fn)
	if first == nil || first != second {
		t.Fatalf("declFuncSig did not memoize the method signature: %p then %p", first, second)
	}
	if first == ft {
		t.Fatalf("method signature reused the receiverless declaration type %p", first)
	}
}
