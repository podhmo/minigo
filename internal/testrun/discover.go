package testrun

import (
	"errors"
	"fmt"
	"go/ast"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/syntax"
)

// testItem is one discovered `func TestXxx(t *testing.T)`.
type testItem struct {
	Name string      // declared name: "TestXxx"
	Pos  string      // declaration position, "file:line"
	File string      // source file (slash-normalized absolute path)
	Pkg  int         // index into the run's loaded test packages
	Decl *index.Decl // the index decl the runner materializes through Engine.Call
}

// unsupportedDecl is a declaration `go test` semantics cover but
// `minigo test` v1 does not: the runner reports each loudly.
type unsupportedDecl struct {
	Name string // declared name: "FuzzXxx"
	Pos  string // "file:line"
	What string // "fuzz target", "example"
}

// malformed is a `Test`-prefixed function whose signature is not the
// test shape — go vet would flag it; the runner reports it as a
// warning but keeps running.
type malformed struct {
	Name string
	Pos  string
	Why  string
}

// discovery is the classified decl list of a built variant package.
type discovery struct {
	Tests       []testItem
	Main        *testItem // func TestMain(m *testing.M), or nil
	Unsupported []unsupportedDecl
	Malformed   []malformed
}

// discoverTests walks the package index (source order) and classifies
// the Test/Benchmark/Fuzz/Example/TestMain declarations found in
// testFiles, appending them to out. pkgIndex is pkg's place among the
// run's test packages. Decls outside testFiles are ignored — a TestXxx
// in a non-test .go file is a regular function, as go test sees it. An
// error is one that keeps go test from building the test binary.
func discoverTests(out *discovery, pkg *runtime.Package, pkgIndex int, testFiles map[string]bool, dir string) error {
	for _, d := range runtime.ConcreteIndex(pkg.Index).Decls {
		if d.Kind != index.FuncDecl || d.Func == nil || d.File == nil {
			continue
		}
		if !testFiles[d.File.Name] {
			continue
		}
		pos := declPos(pkg, d, dir)
		name := d.Name
		switch {
		case name == "TestMain" && !isTestFunc(d.Func, d.File, "T"):
			switch {
			case !isTestFunc(d.Func, d.File, "M"):
				return fmt.Errorf("%s: wrong signature for TestMain, must be: func TestMain(m *testing.M)", pos)
			case out.Main != nil:
				return errors.New("multiple definitions of TestMain")
			}
			out.Main = &testItem{Name: name, Pos: pos, File: d.File.Name, Pkg: pkgIndex, Decl: d}
		case isTestName(name, "Test"):
			if isTestFunc(d.Func, d.File, "T") {
				out.Tests = append(out.Tests, testItem{Name: name, Pos: pos, File: d.File.Name, Pkg: pkgIndex, Decl: d})
			} else {
				out.Malformed = append(out.Malformed, malformed{Name: name, Pos: pos,
					Why: "want func TestXxx(t *testing.T)"})
			}
		case isTestName(name, "Benchmark"):
			// Benchmarks compile into the test variant but, like `go test`
			// without -bench, do not run. There is no benchmark runner yet,
			// so their presence is neither a test nor a suite failure.
			if !isTestFunc(d.Func, d.File, "B") {
				out.Malformed = append(out.Malformed, malformed{Name: name, Pos: pos,
					Why: "want func BenchmarkXxx(b *testing.B)"})
			}
		case isTestName(name, "Fuzz"):
			if isTestFunc(d.Func, d.File, "F") {
				out.Unsupported = append(out.Unsupported, unsupportedDecl{
					Name: name, Pos: pos, What: "fuzz target"})
			} else {
				out.Malformed = append(out.Malformed, malformed{Name: name, Pos: pos,
					Why: "want func FuzzXxx(f *testing.F)"})
			}
		case isTestName(name, "Example"):
			// go test runs only an example with an // Output: comment, so
			// that one fails the suite as unsupported. It gates nothing:
			// the tests beside it still run.
			if hasOutputComment(d) {
				out.Unsupported = append(out.Unsupported, unsupportedDecl{
					Name: name, Pos: pos, What: "example"})
			}
		}
	}
	return nil
}

// declPos renders the declaration's position relative to the package
// dir when possible, like go test's "foo_test.go:12" spelling.
func declPos(pkg *runtime.Package, d *index.Decl, dir string) string {
	p := pkg.Fset.Position(d.Func.Pos())
	file := p.Filename
	if rel, err := filepath.Rel(dir, file); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
		file = filepath.ToSlash(rel)
	}
	return fmt.Sprintf("%s:%d", file, p.Line)
}

// isTestName reports whether name is a test-like declaration under
// prefix ("Test", "Benchmark", "Fuzz", "Example"): the byte after the
// prefix must not be a lowercase letter (so "Testx" is not a test) —
// the same rule cmd/go's testmain generation applies.
func isTestName(name, prefix string) bool {
	if !strings.HasPrefix(name, prefix) {
		return false
	}
	if len(name) == len(prefix) {
		return true // "Test" itself is a test name
	}
	r, _ := utf8.DecodeRuneInString(name[len(prefix):])
	return !unicode.IsLower(r)
}

// isTestFunc reports whether fn has the signature `func(*testing.<member>)`:
// exactly one parameter whose type is `*pkg.Member` where pkg is this
// file's local name for the "testing" import path — including renamed
// (`import tt "testing"`) and dot imports.
func isTestFunc(fn *ast.FuncDecl, file *syntax.File, member string) bool {
	if fn.Type.Params == nil || len(fn.Type.Params.List) != 1 || fn.Type.Results != nil {
		return false
	}
	fld := fn.Type.Params.List[0]
	if len(fld.Names) > 1 {
		// `func TestX(t, u *testing.T)` is one field but two parameters.
		return false
	}
	star, ok := fld.Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	switch x := star.X.(type) {
	case *ast.SelectorExpr:
		// *pkg.Member
		sel, ok := x.X.(*ast.Ident)
		if !ok || x.Sel.Name != member {
			return false
		}
		return importPathOf(file, sel.Name) == "testing"
	case *ast.Ident:
		// *Member via `import . "testing"`
		if x.Name != member {
			return false
		}
		return importPathOf(file, ".") == "testing"
	}
	return false
}

// importPathOf maps a file's local import name to its path: the
// package-name basename for a plain import, an explicit alias, or "."
// for a dot import.
func importPathOf(file *syntax.File, local string) string {
	for _, imp := range file.Imports {
		if imp.LocalName() == local {
			return imp.Path
		}
	}
	return ""
}

// outputPrefix is go/doc's marker of an example that go test runs.
var outputPrefix = regexp.MustCompile(`(?i)^[[:space:]]*(unordered )?output:`)

// hasOutputComment reports whether the example function ends with an
// "// Output:" (or "// Unordered output:") comment, which makes go test run
// it. Like go/doc it reads only the last comment of the body.
func hasOutputComment(d *index.Decl) bool {
	body := d.Func.Body
	if body == nil {
		return false
	}
	var last *ast.CommentGroup
	for _, cg := range d.File.AST.Comments {
		if cg.Pos() >= body.Lbrace && cg.End() <= body.Rbrace {
			last = cg
		}
	}
	return last != nil && outputPrefix.MatchString(last.Text())
}
