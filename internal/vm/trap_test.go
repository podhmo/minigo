package vm

import (
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/syntax"
)

func TestTrapFromConstCarriesStableCode(t *testing.T) {
	got := trapFromConst(0, runtime.TrapSpec{Code: runtime.TrapCodeUnsupported, Reason: "unsupported expression"})
	if diff := cmp.Diff(runtime.TrapCodeUnsupported, got.Code); diff != "" {
		t.Errorf("TrapSpec code (-want +got):\n%s", diff)
	}

	legacy := trapFromConst(0, "legacy trap")
	if diff := cmp.Diff(runtime.TrapCodeRuntime, legacy.Code); diff != "" {
		t.Errorf("legacy trap code (-want +got):\n%s", diff)
	}
}

func TestSourceSnippetCaret(t *testing.T) {
	for _, tt := range []struct {
		name      string
		line      string
		column    int
		wantText  string
		wantCaret int
	}{
		{"leading tab", "\tpanic(\"x\")", 2, `panic("x")`, 1},
		{"ascii expression", "func Wrap() { boom() }", 15, "func Wrap() { boom() }", 15},
		{"inline tab", "x := 1;\tpanic(\"x\")", 9, `x := 1;    panic("x")`, 12},
		{"wide rune before position", "println(\"あ\"); panic(\"x\")", 17, `println("あ"); panic("x")`, 16},
		{"combining mark before position", "println(\"e\u0301\"); panic(\"x\")", 17, `println("é"); panic("x")`, 15},
		{"fallback without exact position", "\tpanic(\"x\")", 0, `panic("x")`, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			text, caret := sourceSnippet(tt.line, tt.column, tt.column > 0)
			if diff := cmp.Diff(tt.wantText, text); diff != "" {
				t.Errorf("text (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.wantCaret, caret); diff != "" {
				t.Errorf("caret (-want +got):\n%s", diff)
			}
		})
	}
}

func TestFrameLineSuppressesColumnForFallbackPosition(t *testing.T) {
	src := []byte("package main\n\nfunc f() {\n\tpanic(\"x\")\n}\n")
	fset := token.NewFileSet()
	sf, err := syntax.ParseFile(fset, "main.go", src)
	if err != nil {
		t.Fatal(err)
	}
	var pos token.Pos
	ast.Inspect(sf.AST, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			pos = c.Pos()
			return false
		}
		return true
	})
	if !pos.IsValid() {
		t.Fatal("panic call not found")
	}
	pkg := &runtime.Package{PackageImage: runtime.PackageImage{
		Fset:       fset,
		FileByName: map[string]*syntax.File{"main.go": sf},
	}}
	fr := &frame{fn: &runtime.Function{Pkg: pkg}}
	v := &VM{}

	exact := v.frameLine(fr, pos, "f()", true)
	wantExact := "at main.go:4:2 in f()\n\t\tpanic(\"x\")\n\t\t^"
	if diff := cmp.Diff(wantExact, exact); diff != "" {
		t.Errorf("exact frame (-want +got):\n%s", diff)
	}

	fallback := v.frameLine(fr, pos, "f()", false)
	wantFallback := "at main.go:4 in f()\n\t\tpanic(\"x\")"
	if diff := cmp.Diff(wantFallback, fallback); diff != "" {
		t.Errorf("fallback frame (-want +got):\n%s", diff)
	}
}

func TestDisplayFilenameCwdRelative(t *testing.T) {
	cwd := t.TempDir()
	outside := t.TempDir()
	v := &VM{H: Hooks{CwdAbs: func(p string) string {
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(cwd, p)
	}}}
	inside := filepath.Join(cwd, "sub", "x.go")
	if diff := cmp.Diff("./sub/x.go", v.displayFilename(inside)); diff != "" {
		t.Errorf("inside cwd (-want +got):\n%s", diff)
	}
	outsideFile := filepath.Join(outside, "x.go")
	if diff := cmp.Diff(filepath.ToSlash(outsideFile), v.displayFilename(outsideFile)); diff != "" {
		t.Errorf("outside cwd (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff("repl.go", v.displayFilename("repl.go")); diff != "" {
		t.Errorf("in-memory name (-want +got):\n%s", diff)
	}
}

func TestTrapCodeForErr(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
		want runtime.TrapCode
	}{
		{"undefined", fmt.Errorf("outer: %w", &runtime.UndefinedError{Reason: "undefined: x"}), runtime.TrapCodeUndefined},
		{"host conversion", fmt.Errorf("outer: %w", &hostbridge.ConversionError{Err: errors.New("bad value")}), runtime.TrapCodeHostConversion},
		{"existing trap", fmt.Errorf("outer: %w", &runtime.Trap{Code: runtime.TrapCodeUndefined}), runtime.TrapCodeUndefined},
		{"generic", errors.New("boom"), runtime.TrapCodeRuntime},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if diff := cmp.Diff(tt.want, trapCodeForErr(tt.err)); diff != "" {
				t.Errorf("trap code (-want +got):\n%s", diff)
			}
		})
	}
}
