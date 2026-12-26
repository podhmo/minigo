package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/internal/affected"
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

func withRootPkg(t *testing.T) string {
	t.Helper()
	root := testRepo(t)
	writeTree(t, root, map[string]string{
		"root.go":      "package m\n",
		"root_test.go": "package m\n",
	})
	return root
}

func TestRenderDirAndJSON(t *testing.T) {
	root := testRepo(t)
	d, err := affected.Detect(root, []string{"a/a.go"}, affected.Options{})
	if err != nil {
		t.Fatal(err)
	}

	out, err := render(d, "dir")
	if err != nil {
		t.Fatal(err)
	}
	wantDirs := "a\nb\nc\ndepgen\ne\nsub/x\n"
	if diff := cmp.Diff(wantDirs, string(out)); diff != "" {
		t.Errorf("dir output mismatch (-want +got):\n%s", diff)
	}

	out, err = render(d, "json")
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
	d, err := affected.Detect(root, []string{"sub/x/x.go"}, affected.Options{})
	if err != nil {
		t.Fatal(err)
	}
	out, err := render(d, "space")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(out), "example.com/sub/x\n"; got != want {
		t.Errorf("space output = %q, want %q", got, want)
	}
}

func TestEmptyChangeSetProducesEmptyOutput(t *testing.T) {
	root := testRepo(t)
	d, err := affected.Detect(root, nil, affected.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"pkg", "space", "dir"} {
		out, err := render(d, format)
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
	out, err := render(d, "json")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(out), "[]\n"; got != want {
		t.Errorf("format json: got %q, want %q", got, want)
	}
}
