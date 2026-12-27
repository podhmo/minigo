package navigate

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestBodies: the ranges are the bodies the parser finds.
func TestBodies(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"plain", "func f() { g() }\n\nfunc (t T) m(a int) (b int, err error) {\n\treturn\n}\n"},
		{"empty and missing", "func f() {}\n\nfunc asm(a int) int\n\nfunc g() { x() }\n"},
		{"braces in the signature", "func f(a struct{ x int }, b interface{ M() }) struct{ y int } {\n\treturn z\n}\n\nfunc g() interface{} { return 1 }\n\nfunc h[T interface{ ~int }]() func() { return nil }\n"},
		{"braces in literals", "func f() {\n\t_ = \"}\\\"}\"\n\t_ = '}'\n\t_ = '\\''\n\t_ = `}\nfunc x() {`\n}\n\nfunc g() { y() }\n"},
		{"braces in comments", "func f() { // }\n\t/* } */ /* it's */\n\tg() // don't\n}\n\n// func no() {\nfunc g( // {\n) {\n\ty()\n}\n"},
		{"other declarations", "var v = func() int { return 1 }\n\ntype T struct {\n\tf func() // }\n}\n\nfunc g() { y() }\n"},
	} {
		src := "package p\n\n" + tc.src
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "", src, 0)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		var want [][2]int
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil && fd.Body.Lbrace+1 < fd.Body.Rbrace {
				want = append(want, [2]int{fset.Position(fd.Body.Lbrace).Offset + 1, fset.Position(fd.Body.Rbrace).Offset})
			}
		}
		got, ok := bodies([]byte(src))
		if diff := cmp.Diff(want, got); diff != "" || !ok {
			t.Errorf("%s: ok = %v, mismatch (-want +got):\n%s", tc.name, ok, diff)
		}
	}
	// A missing brace must not hide the declarations after it, even when
	// an extra one evens out the count.
	if got, ok := bodies([]byte("package p\n\nfunc f() {\n\tif x {\n}\n\nfunc g() {}\n\nfunc h() { } }\n")); ok {
		t.Errorf("unbalanced braces: %v", got)
	}
}

// TestSkeletonResultType: a comment hides from bodies that the first braces
// belong to the result type. The file is then parsed in full.
func TestSkeletonResultType(t *testing.T) {
	n := writeModule(t, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.27\n",
		"a.go":   "package m\n\ntype T struct{}\n\nfunc (T) M() {}\n\nfunc get() struct /* wrapper */ { T } { panic(1) }\n",
		"b.go":   "package m\n\nfunc use() { get().M() }\n",
	})
	r, err := n.Refs("T.M", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Refs) != 1 || len(r.Undecided) > 0 {
		t.Errorf("refs %v, undecided %v; want one reference", r.Refs, r.Undecided)
	}
}

// TestSkeleton: bodies are only parsed for the name they spell, a second
// search included, and a syntax error in one is reported then.
func TestSkeleton(t *testing.T) {
	n := writeModule(t, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.27\n",
		"a.go":   "package m\n\nfunc A() {}\n\nfunc B() {}\n\nfunc useA() {\n\tA()\n}\n\nfunc useB() { B(); BB() }\n\nfunc BB() {}\n",
		"b.go":   "package m\n\nfunc bad() {\n\tB()\n\tx := := 1\n}\n",
	})
	if _, _, err := n.Symbols("A", 0); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		symbol string
		want   []int
		notes  int
	}{{"A", []int{8}, 0}, {"B", []int{11, 4}, 1}, {"A", []int{8}, 1}} {
		r, err := n.Refs(tc.symbol, 0)
		if err != nil {
			t.Fatal(err)
		}
		var got []int
		for _, ref := range r.Refs {
			got = append(got, ref.Line)
		}
		if !slices.Equal(got, tc.want) || len(n.Notes()) != tc.notes {
			t.Errorf("refs %s: lines %v, want %v; notes %q, want %d", tc.symbol, got, tc.want, n.Notes(), tc.notes)
		}
	}
}
