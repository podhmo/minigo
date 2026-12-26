package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// writeTree materializes a synthetic repository: path -> file content.
func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// testRepo builds a two-module tree:
//
//	example.com/m   a <- b <- c        (b's external _test pkg also imports a and tdep)
//	                a <- d <- e        (d has no tests)
//	                a <- depgen        ("generated" style package, has tests)
//	                tdep, util, broken (util: isolated; broken: unparseable)
//	example.com/sub x imports a        (cross-module edge)
func testRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"go.mod":            "module example.com/m\n\ngo 1.26.0\n",
		"a/a.go":            "package a\n",
		"a/a_test.go":       "package a\n",
		"a/testdata/fix.go": "package fix\n", // skipped by the walk
		"b/b.go":            "package b\n\nimport \"example.com/m/a\"\n",
		"b/b_test.go":       "package b_test\n\nimport (\n\t\"example.com/m/a\"\n\t\"example.com/m/tdep\"\n)\n",
		"c/c.go":            "package c\n\nimport \"example.com/m/b\"\n",
		"c/c_test.go":       "package c\n",
		"d/d.go":            "package d\n\nimport \"example.com/m/a\"\n", // no tests
		"e/e.go":            "package e\n\nimport \"example.com/m/d\"\n",
		"e/e_test.go":       "package e\n",
		"depgen/depgen.go":  "package depgen\n\nimport \"example.com/m/a\"\n",
		"depgen/d_test.go":  "package depgen\n",
		"tdep/t.go":         "package tdep\n",
		"tdep/t_test.go":    "package tdep\n",
		"util/u.go":         "package util\n",                 // isolated, no tests
		"broken/b.go":       "package broken\nfunc broken(\n", // body error: invisible to ImportsOnly by design
		"sub/go.mod":        "module example.com/sub\n\ngo 1.26.0\n",
		"sub/x/x.go":        "package x\n\nimport \"example.com/m/a\"\n",
		"sub/x/x_test.go":   "package x\n",
	})
	return root
}

func keptPaths(t *testing.T, d *detection) []string {
	t.Helper()
	var paths []string
	for _, p := range d.packages {
		paths = append(paths, p.importPath)
	}
	return paths
}

func droppedPaths(t *testing.T, d *detection) []string {
	t.Helper()
	var paths []string
	for _, p := range d.dropped {
		paths = append(paths, p.importPath)
	}
	return paths
}

func TestDetectChangedPropagatesThroughReverseDeps(t *testing.T) {
	root := testRepo(t)
	d, err := detectChanged(root, []string{"a/a.go"}, options{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"example.com/m/a",
		"example.com/m/b",
		"example.com/m/c",
		"example.com/m/depgen",
		"example.com/m/e",
		"example.com/sub/x",
	}
	if diff := cmp.Diff(want, keptPaths(t, d)); diff != "" {
		t.Errorf("kept mismatch (-want +got):\n%s", diff)
	}
	// d has no tests and is excluded from output, but the change still
	// reached e through it.
	if diff := cmp.Diff([]string{"example.com/m/d"}, droppedPaths(t, d)); diff != "" {
		t.Errorf("dropped mismatch (-want +got):\n%s", diff)
	}
	if len(d.warnings) != 0 {
		t.Errorf("unexpected warnings: %v", d.warnings)
	}
}

func TestTestOnlyDependencyCreatesAnEdge(t *testing.T) {
	root := testRepo(t)
	// tdep is imported only by b's external test package.
	d, err := detectChanged(root, []string{"tdep/t.go"}, options{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"example.com/m/b", "example.com/m/c", "example.com/m/tdep"}
	if diff := cmp.Diff(want, keptPaths(t, d)); diff != "" {
		t.Errorf("kept mismatch (-want +got):\n%s", diff)
	}
}

func TestChangeToTestFileResolvesToItsPackage(t *testing.T) {
	root := testRepo(t)
	d, err := detectChanged(root, []string{"c/c_test.go"}, options{})
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]string{"example.com/m/c"}, keptPaths(t, d)); diff != "" {
		t.Errorf("kept mismatch (-want +got):\n%s", diff)
	}
}

func TestNestedModuleChangeStaysInModule(t *testing.T) {
	root := testRepo(t)
	d, err := detectChanged(root, []string{"sub/x/x.go"}, options{})
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]string{"example.com/sub/x"}, keptPaths(t, d)); diff != "" {
		t.Errorf("kept mismatch (-want +got):\n%s", diff)
	}
}

func TestIncludeUntested(t *testing.T) {
	root := testRepo(t)
	d, err := detectChanged(root, []string{"a/a.go"}, options{includeUntested: true})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"example.com/m/a",
		"example.com/m/b",
		"example.com/m/c",
		"example.com/m/d",
		"example.com/m/depgen",
		"example.com/m/e",
		"example.com/sub/x",
	}
	if diff := cmp.Diff(want, keptPaths(t, d)); diff != "" {
		t.Errorf("kept mismatch (-want +got):\n%s", diff)
	}
}

func TestExcludeDropsMatchedPathsOnly(t *testing.T) {
	root := testRepo(t)
	re := regexp.MustCompile(`depgen`)
	d, err := detectChanged(root, []string{"a/a.go"}, options{exclude: []*regexp.Regexp{re}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"example.com/m/a",
		"example.com/m/b",
		"example.com/m/c",
		"example.com/m/e",
		"example.com/sub/x",
	}
	if diff := cmp.Diff(want, keptPaths(t, d)); diff != "" {
		t.Errorf("kept mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"example.com/m/d", "example.com/m/depgen"}, droppedPaths(t, d)); diff != "" {
		t.Errorf("dropped mismatch (-want +got):\n%s", diff)
	}
}

func TestUnresolvableFilesWarnButDoNotFail(t *testing.T) {
	root := testRepo(t)
	changed := []string{
		"gone/g.go",         // deleted directory
		"a/testdata/fix.go", // testdata is not scanned
		"docs/README.md",    // non-go input: ignored silently
		"a/no-such-file.go", // missing file in a live dir: resolves via dir
		"README.md",         // exists at root but not .go
	}
	writeTree(t, root, map[string]string{"README.md": "hi\n"})
	d, err := detectChanged(root, changed, options{})
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]string{
		"example.com/m/a",
		"example.com/m/b",
		"example.com/m/c",
		"example.com/m/depgen",
		"example.com/m/e",
		"example.com/sub/x",
	}, keptPaths(t, d)); diff != "" {
		t.Errorf("kept mismatch (-want +got):\n%s", diff)
	}
	if len(d.warnings) != 2 {
		t.Fatalf("want 2 warnings, got %d: %v", len(d.warnings), d.warnings)
	}
}

func TestRenderDirAndJSON(t *testing.T) {
	root := testRepo(t)
	d, err := detectChanged(root, []string{"a/a.go"}, options{})
	if err != nil {
		t.Fatal(err)
	}

	out, err := d.render("dir")
	if err != nil {
		t.Fatal(err)
	}
	wantDirs := "a\nb\nc\ndepgen\ne\nsub/x\n"
	if diff := cmp.Diff(wantDirs, string(out)); diff != "" {
		t.Errorf("dir output mismatch (-want +got):\n%s", diff)
	}

	out, err = d.render("json")
	if err != nil {
		t.Fatal(err)
	}
	var groups []moduleGroup
	if err := json.Unmarshal(out, &groups); err != nil {
		t.Fatal(err)
	}
	want := []moduleGroup{
		{ModuleDir: ".", ModulePath: "example.com/m", Packages: []string{
			"example.com/m/a", "example.com/m/b", "example.com/m/c",
			"example.com/m/depgen", "example.com/m/e",
		}},
		{ModuleDir: "sub", ModulePath: "example.com/sub", Packages: []string{
			"example.com/sub/x",
		}},
	}
	if diff := cmp.Diff(want, groups); diff != "" {
		t.Errorf("json output mismatch (-want +got):\n%s", diff)
	}
}

func TestRenderSpace(t *testing.T) {
	root := testRepo(t)
	d, err := detectChanged(root, []string{"sub/x/x.go"}, options{})
	if err != nil {
		t.Fatal(err)
	}
	out, err := d.render("space")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(out), "example.com/sub/x\n"; got != want {
		t.Errorf("space output = %q, want %q", got, want)
	}
}

func TestEmptyChangeSetProducesEmptyOutput(t *testing.T) {
	root := testRepo(t)
	d, err := detectChanged(root, nil, options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"pkg", "space", "dir"} {
		out, err := d.render(format)
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 0 {
			t.Errorf("format %q: want empty output, got %q", format, out)
		}
	}
	// json is the exception: an empty set is a valid empty array so a
	// pipeline still parses the output, not the literal "null" a nil
	// slice would marshal to.
	out, err := d.render("json")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(out), "[]\n"; got != want {
		t.Errorf("format json: got %q, want %q", got, want)
	}
}

// A broken go.mod aborts the whole run (by design — no degrade), so its
// error must name the offending file; an unnamed failure would send the
// user hunting every go.mod under -root.
func TestModulePathOfErrorsNameTheFile(t *testing.T) {
	dir := t.TempDir()

	// A "go.mod" that is a directory: the underlying read error must
	// surface with the path attached.
	modDir := filepath.Join(dir, "gomoddir")
	if err := os.Mkdir(modDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dirAsMod := filepath.Join(modDir, "go.mod")
	if err := os.Mkdir(dirAsMod, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := modulePathOf(dirAsMod); err == nil {
		t.Error("directory go.mod: want error, got nil")
	} else if !strings.Contains(err.Error(), dirAsMod) {
		t.Errorf("directory go.mod: error %q does not name the path", err)
	}

	// Scanner-level failure (a line beyond the buffer): the path was
	// missing from this error before the wrap.
	bad := filepath.Join(dir, "bad")
	if err := os.Mkdir(bad, 0o755); err != nil {
		t.Fatal(err)
	}
	badMod := filepath.Join(bad, "go.mod")
	if err := os.WriteFile(badMod, []byte(strings.Repeat("x", 100000)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := modulePathOf(badMod); err == nil {
		t.Error("oversized go.mod line: want error, got nil")
	} else if !strings.Contains(err.Error(), badMod) {
		t.Errorf("oversized go.mod line: error %q does not name the path", err)
	}
}

// Same contract at the detect level: one malformed nested go.mod aborts
// the scan, and the error says which file broke it.
func TestBrokenGoModAbortsNamingItsPath(t *testing.T) {
	root := testRepo(t)
	writeTree(t, root, map[string]string{"sub/broken/go.mod": "go 1.26.0\n"}) // no module directive
	broken := filepath.Join(root, "sub", "broken", "go.mod")
	if _, err := detectChanged(root, []string{"a/a.go"}, options{}); err == nil {
		t.Fatal("want abort on broken nested go.mod")
	} else if !strings.Contains(err.Error(), broken) {
		t.Errorf("error %q does not name the broken go.mod", err)
	}
}

func TestModulePathOfHandlesCommentsAndQuotes(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		content string
		want    string
	}{
		{"module example.com/m\n", "example.com/m"},
		{"module example.com/m // trailing comment\n", "example.com/m"},
		{"module \"example.com/m\"\n", "example.com/m"},
		{"module \"example.com/m\" // both\n", "example.com/m"},
		{"// lead\nmodule example.com/m\ngo 1.26.0\n", "example.com/m"},
		// The block form `go mod edit` accepts: '(' ends the line and
		// the path follows on its own line; comments are fine inside.
		{"module (\n\texample.com/m\n)\n", "example.com/m"},
		{"module (\n\t// comment inside block\n\texample.com/m\n)\n", "example.com/m"},
		{"module (\n\texample.com/m\n)\ngo 1.26.0\n", "example.com/m"},
		{"module (\n\t\"example.com/m\"\n)\n", "example.com/m"},
	} {
		path := filepath.Join(dir, "go.mod")
		if err := os.WriteFile(path, []byte(tc.content), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := modulePathOf(path)
		if err != nil {
			t.Fatalf("content %q: %v", tc.content, err)
		}
		if got != tc.want {
			t.Errorf("content %q: got %q, want %q", tc.content, got, tc.want)
		}
	}
}

// Declarations `go mod edit` rejects must abort naming the file — a
// misread module path would corrupt every import lookup downstream.
func TestModulePathOfRejectsMalformedDirectives(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name    string
		content string
	}{
		{"no args", "module\n"},
		{"extra arg", "module example.com/m extra\n"},
		{"unterminated quote", "module \"example.com/m\n"},
		{"escape at the end of the line", "module \"example.com/m\\\n"},
		{"backquoted path", "module `example.com/m`\n"},
		{"quote inside bare path", "module example.com/m\"x\n"},
		{"single-line block", "module ( example.com/m )\n"},
		{"block not closed", "module (\n\texample.com/m\n"},
		{"block two args", "module (\n\ta b\n)\n"},
		{"block close mid-line", "module (\n\texample.com/m ) junk\n)\n"},
		{"block nested paren", "module (\n\t(\n)\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, "go.mod")
			if err := os.WriteFile(path, []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := modulePathOf(path); err == nil {
				t.Fatalf("content %q: want error, got nil", tc.content)
			} else if !strings.Contains(err.Error(), path) {
				t.Errorf("content %q: error %q does not name the go.mod", tc.content, err)
			}
		})
	}
}

func TestDirectoryAndBackslashInputsWarn(t *testing.T) {
	root := testRepo(t)
	writeTree(t, root, map[string]string{"x.go/inner.go": "package z\n"})
	inputs := []string{
		"a",      // a real directory, no .go suffix: used to drop silently
		"x.go",   // a directory whose name ends in .go: used to mis-seed its parent
		`a\a.go`, // Windows-style separator on a unix run
		"a/a.go", // a real file still resolves
	}
	// A real file may legitimately contain '\' on unix: it must resolve,
	// not warn. Only nonexistent '\' paths are Windows-separator mistakes.
	unixBackslash := filepath.Separator != '\\'
	if unixBackslash {
		writeTree(t, root, map[string]string{`a/we\ird.go`: "package a\n"})
		inputs = append(inputs, `a/we\ird.go`)
	}
	d, err := detectChanged(root, inputs, options{})
	if err != nil {
		t.Fatal(err)
	}
	var warnText string
	for _, w := range d.warnings {
		warnText += w + "\n"
	}
	for _, want := range []string{"a: is a directory", "x.go: is a directory", `a\a.go: contains '\'`} {
		if !strings.Contains(warnText, want) {
			t.Errorf("want a warning containing %q, got:\n%s", want, warnText)
		}
	}
	if unixBackslash && strings.Contains(warnText, `we\ird.go`) {
		t.Errorf("existing a/we\\ird.go must not warn, got:\n%s", warnText)
	}
	// Only the real file seeded anything.
	if len(keptPaths(t, d)) == 0 {
		t.Error("a/a.go should still seed its affected set")
	}
}

func TestNotInGraphWarningsSayWhy(t *testing.T) {
	root := testRepo(t)
	writeTree(t, root, map[string]string{"docs/note.md": "hi\n"})
	d, err := detectChanged(root, []string{
		"../escape/x.go",    // resolves outside -root
		"gone/g.go",         // directory does not exist
		"a/testdata/fix.go", // skipped by convention
		"docs/x.go",         // exists, no .go files
	}, options{})
	if err != nil {
		t.Fatal(err)
	}
	var warnText string
	for _, w := range d.warnings {
		warnText += w + "\n"
	}
	for _, want := range []string{
		"../escape/x.go: outside -root",
		"gone/g.go: directory gone does not exist",
		"a/testdata/fix.go: directory a/testdata is skipped by the walk",
		"docs/x.go: directory docs has no .go files",
	} {
		if !strings.Contains(warnText, want) {
			t.Errorf("want a warning containing %q, got:\n%s", want, warnText)
		}
	}
}

func TestGoModNamedDirectoryDoesNotHidePackage(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"go.mod":             "module example.com/m\n",
		"a/a.go":             "package a\n",
		"a/a_test.go":        "package a\n",
		"a/go.mod/keepme.md": "notes\n", // a subdirectory named go.mod is not a module
	})
	d, err := detectChanged(root, []string{"a/a.go"}, options{})
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]string{"example.com/m/a"}, keptPaths(t, d)); diff != "" {
		t.Errorf("kept mismatch (-want +got):\n%s", diff)
	}
}

func TestParseErrorKeepsRecoveredImportsAndWarns(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"go.mod":          "module example.com/m\n",
		"a/a.go":          "package a\n",
		"a/a_test.go":     "package a\n",
		"bad/bad.go":      "package bad\n\nimport \"example.com/m/a\"\nimport (\n", // truncated decl
		"bad/bad_test.go": "package bad\n",
	})
	d, err := detectChanged(root, []string{"a/a.go"}, options{})
	if err != nil {
		t.Fatal(err)
	}
	// The truncated second import decl errors, but the recovered import
	// still creates the a→bad edge — and the failure is loud.
	if diff := cmp.Diff([]string{"example.com/m/a", "example.com/m/bad"}, keptPaths(t, d)); diff != "" {
		t.Errorf("kept mismatch (-want +got):\n%s", diff)
	}
	found := false
	for _, w := range d.warnings {
		if strings.Contains(w, "bad.go") {
			found = true
		}
	}
	if !found {
		t.Errorf("want a parse warning mentioning bad.go, got %v", d.warnings)
	}
}

// withRootPkg returns the testRepo plus a tested package at its root, so
// basename-only inputs have a root package to magnet onto.
func withRootPkg(t *testing.T) string {
	t.Helper()
	root := testRepo(t)
	writeTree(t, root, map[string]string{
		"root.go":      "package m\n",
		"root_test.go": "package m\n",
	})
	return root
}

var allTestPkgs = []string{
	"example.com/m",
	"example.com/m/a",
	"example.com/m/b",
	"example.com/m/c",
	"example.com/m/depgen",
	"example.com/m/e",
	"example.com/m/tdep",
	"example.com/sub/x",
}

func TestOnUnresolvedAllFallsBackToEveryPackage(t *testing.T) {
	root := withRootPkg(t)
	for _, inputs := range [][]string{
		{"a/testdata/fix.go"}, // exists, but testdata is skipped by the walk
		{"go.mod"},            // not a .go file — module files change everything anyway
		{"README.md"},         // not a .go file
		{"typo.go"},           // missing basename: would otherwise magnet onto the root pkg
		{"gone/g.go"},         // a deleted directory
		{"a/old.go"},          // rename old path: missing in an existing dir
		{"a/deleted.go"},      // deleted file: dir resolution is no longer verifiable
		{"a"},                 // a directory, not a file
		{`a\a.go`},            // a Windows separator pointing at nothing
		{"a/a.go", "go.mod"},  // one bad input ruins an otherwise good set
	} {
		d, err := detectChanged(root, inputs, options{onUnresolvedAll: true})
		if err != nil {
			t.Fatalf("%v: %v", inputs, err)
		}
		if diff := cmp.Diff(allTestPkgs, keptPaths(t, d)); diff != "" {
			t.Errorf("%v: fallback mismatch (-want +got):\n%s", inputs, diff)
		}
		found := false
		for _, w := range d.warnings {
			if strings.Contains(w, "listing every package") {
				found = true
			}
		}
		if !found {
			t.Errorf("%v: want a fallback warning, got %v", inputs, d.warnings)
		}
	}
}

func TestOnUnresolvedAllRespectsFilters(t *testing.T) {
	root := withRootPkg(t)
	// -exclude applies after the fallback, same as after a BFS.
	d, err := detectChanged(root, []string{"go.mod"}, options{
		onUnresolvedAll: true,
		exclude:         []*regexp.Regexp{regexp.MustCompile(`example\.com/m/b`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"example.com/m",
		"example.com/m/a",
		"example.com/m/c",
		"example.com/m/depgen",
		"example.com/m/e",
		"example.com/m/tdep",
		"example.com/sub/x",
	}
	if diff := cmp.Diff(want, keptPaths(t, d)); diff != "" {
		t.Errorf("exclude mismatch (-want +got):\n%s", diff)
	}
	// -include-untested widens the fallback to untested packages too.
	d, err = detectChanged(root, []string{"go.mod"}, options{
		onUnresolvedAll: true,
		includeUntested: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	wantAll := append(append([]string{}, allTestPkgs[:6]...),
		"example.com/m/broken", "example.com/m/d", "example.com/m/util")
	wantAll = append(wantAll, allTestPkgs[6:]...)
	sort.Strings(wantAll)
	if diff := cmp.Diff(wantAll, keptPaths(t, d)); diff != "" {
		t.Errorf("include-untested mismatch (-want +got):\n%s", diff)
	}
}

func TestOnUnresolvedWarnKeepsOldBehavior(t *testing.T) {
	root := withRootPkg(t)
	// Default warn mode: a missing .go in an existing dir still resolves
	// through its directory (deleted-file semantics) instead of
	// falling back.
	d, err := detectChanged(root, []string{"a/old.go"}, options{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"example.com/m/a",
		"example.com/m/b",
		"example.com/m/c",
		"example.com/m/depgen",
		"example.com/m/e",
		"example.com/sub/x",
	}
	if diff := cmp.Diff(want, keptPaths(t, d)); diff != "" {
		t.Errorf("deleted-file resolution mismatch (-want +got):\n%s", diff)
	}
	// And a non-.go input is still ignored silently, no warning.
	d, err = detectChanged(root, []string{"go.mod"}, options{})
	if err != nil {
		t.Fatal(err)
	}
	if got := keptPaths(t, d); len(got) != 0 {
		t.Errorf("go.mod should produce no packages, got %v", got)
	}
	if len(d.warnings) != 0 {
		t.Errorf("go.mod should not warn in warn mode, got %v", d.warnings)
	}
}

// Import literals are decoded as Go strings: a backquoted raw string or
// an escaped path still names the same dependency, and a literal that
// cannot be decoded is loud, not silently dropped.
func TestImportLiteralDecoding(t *testing.T) {
	for _, imp := range []string{
		"import `example.com/m/a`\n",
		"import \"example.com/m/\\x61\"\n",
	} {
		t.Run(imp[:6]+imp[7:12], func(t *testing.T) {
			root := t.TempDir()
			writeTree(t, root, map[string]string{
				"go.mod":      "module example.com/m\n",
				"a/a.go":      "package a\n",
				"a/a_test.go": "package a\n",
				"b/b.go":      "package b\n\n" + imp,
				"b/b_test.go": "package b\n",
			})
			d, err := detectChanged(root, []string{"a/a.go"}, options{})
			if err != nil {
				t.Fatal(err)
			}
			want := []string{"example.com/m/a", "example.com/m/b"}
			if diff := cmp.Diff(want, keptPaths(t, d)); diff != "" {
				t.Errorf("kept mismatch (-want +got):\n%s", diff)
			}
			if len(d.warnings) != 0 {
				t.Errorf("unexpected warnings: %v", d.warnings)
			}
		})
	}
}

func TestMalformedImportLiteralWarnsAndKeepsImport(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"go.mod":      "module example.com/m\n",
		"a/a.go":      "package a\n",
		"a/a_test.go": "package a\n",
		// An illegal escape: the parser recovers the import spec, but the
		// literal cannot be decoded — warn and keep it rather than drop.
		"bad/bad.go":      "package bad\n\nimport \"a\\x\"\n",
		"bad/bad_test.go": "package bad\n",
	})
	d, err := detectChanged(root, []string{"a/a.go"}, options{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, w := range d.warnings {
		if strings.Contains(w, "bad.go") && strings.Contains(w, "malformed import literal") {
			found = true
		}
	}
	if !found {
		t.Errorf("want a malformed-literal warning mentioning bad.go, got %v", d.warnings)
	}
}

// vendorRepo is one module whose package direct imports the vendored
// example.com/dep, which imports example.com/dep/internal/low.
func vendorRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"go.mod":                        "module example.com/m\n\ngo 1.26.0\n",
		"direct/d.go":                   "package direct\n\nimport \"example.com/dep\"\n",
		"direct/d_test.go":              "package direct\n",
		"user/u.go":                     "package user\n\nimport \"example.com/m/direct\"\n",
		"user/u_test.go":                "package user\n",
		"other/o.go":                    "package other\n",
		"other/o_test.go":               "package other\n",
		"vendor/modules.txt":            "# example.com/dep v1.0.0\n",
		"vendor/example.com/dep/dep.go": "package dep\n\nimport _ \"example.com/dep/internal/low\"\n",
		"vendor/example.com/dep/internal/low/low.go": "package low\n",
		// a second module with its own copy of the same dependency
		"sub/go.mod":                        "module example.com/sub\n\ngo 1.26.0\n",
		"sub/s.go":                          "package sub\n\nimport _ \"example.com/dep\"\n",
		"sub/s_test.go":                     "package sub\n",
		"sub/vendor/modules.txt":            "# example.com/dep v1.0.0\n",
		"sub/vendor/example.com/dep/dep.go": "package dep\n",
		"plain/vendor/example.com/dep/x.go": "package dep\n", // no modules.txt
	})
	return root
}

func TestVendoredChangeSelectsItsImporters(t *testing.T) {
	root := vendorRepo(t)
	for _, tt := range []struct {
		name    string
		changed string
		want    []string
		warn    string
	}{
		{"indirect", "vendor/example.com/dep/internal/low/low.go", []string{"example.com/m/direct", "example.com/m/user"}, ""},
		{"other module", "sub/vendor/example.com/dep/dep.go", []string{"example.com/sub"}, ""},
		{"no modules.txt", "plain/vendor/example.com/dep/x.go", nil, "is skipped by the walk"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d, err := detectChanged(root, []string{tt.changed}, options{})
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.want, keptPaths(t, d)); diff != "" {
				t.Errorf("kept mismatch (-want +got):\n%s", diff)
			}
			if got := droppedPaths(t, d); len(got) != 0 {
				t.Errorf("vendored packages listed as dropped: %v", got)
			}
			if got := strings.Join(d.warnings, "\n"); (tt.warn == "") != (got == "") || !strings.Contains(got, tt.warn) {
				t.Errorf("warnings = %q, want %q", got, tt.warn)
			}
		})
	}

	d, err := detectChanged(root, []string{"go.mod"}, options{onUnresolvedAll: true, includeUntested: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range keptPaths(t, d) {
		if strings.HasPrefix(p, "example.com/dep") {
			t.Errorf("-on-unresolved=all lists the vendored %s", p)
		}
	}
}

func TestWorkspaceVendorServesEveryModule(t *testing.T) {
	for _, rootModule := range []bool{false, true} {
		t.Run(fmt.Sprintf("module at the root: %v", rootModule), func(t *testing.T) {
			root := t.TempDir()
			files := map[string]string{
				"go.work":                       "go 1.26.0\n\nuse ./app\n",
				"vendor/modules.txt":            "## workspace\n",
				"vendor/example.com/dep/dep.go": "package dep\n",
				"app/go.mod":                    "module example.com/app\n",
				"app/app.go":                    "package app\n\nimport _ \"example.com/dep\"\n",
				"app/app_test.go":               "package app\n",
			}
			if rootModule {
				files["go.mod"] = "module example.com/root\n"
			}
			writeTree(t, root, files)
			d, err := detectChanged(root, []string{"vendor/example.com/dep/dep.go"}, options{})
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff([]string{"example.com/app"}, keptPaths(t, d)); diff != "" {
				t.Errorf("kept mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestDeletedModuleSelectsEverything(t *testing.T) {
	root := vendorRepo(t)
	if err := os.RemoveAll(filepath.Join(root, "sub")); err != nil {
		t.Fatal(err)
	}
	d, err := detectChanged(root, []string{"sub/go.mod", "sub/s.go"}, options{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"example.com/m/direct", "example.com/m/other", "example.com/m/user"}
	if diff := cmp.Diff(want, keptPaths(t, d)); diff != "" {
		t.Errorf("kept mismatch (-want +got):\n%s", diff)
	}
	if got := strings.Join(d.warnings, "\n"); !strings.Contains(got, "sub/go.mod: the module was deleted") {
		t.Errorf("warnings = %q", got)
	}
}

func TestDeletedPackageSelectsItsImporters(t *testing.T) {
	for _, tt := range []struct {
		name    string
		remove  string
		keep    string // a file that keeps the directory
		changed string
		want    []string
	}{
		{"directory gone", "direct", "", "direct/d.go", []string{"example.com/m/user"}},
		{"directory remains", "direct", "direct/README.md", "direct/d.go", []string{"example.com/m/user"}},
		{"vendored", "vendor/example.com/dep/internal", "", "vendor/example.com/dep/internal/low/low.go", []string{"example.com/m/direct", "example.com/m/user"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := vendorRepo(t)
			if err := os.RemoveAll(filepath.Join(root, tt.remove)); err != nil {
				t.Fatal(err)
			}
			if tt.keep != "" {
				writeTree(t, root, map[string]string{tt.keep: "hi\n"})
			}
			d, err := detectChanged(root, []string{tt.changed}, options{})
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.want, keptPaths(t, d)); diff != "" {
				t.Errorf("kept mismatch (-want +got):\n%s", diff)
			}
			if got := strings.Join(d.warnings, "\n"); !strings.Contains(got, "still import it") {
				t.Errorf("warnings = %q", got)
			}
		})
	}
}
