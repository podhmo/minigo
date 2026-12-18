package main

import (
	"bytes"
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

var update = flag.Bool("update", false, "rewrite the golden files under testdata")

func TestLowerName(t *testing.T) {
	for in, want := range map[string]string{
		"Foo":        "foo",
		"FooBar":     "fooBar",
		"HTTPClient": "httpClient",
		"ID":         "id",
		"URLs":       "urls",
		"X":          "x",
		"XMLHTTP":    "xmlhttp",
		"A1":         "a1",
		"Ünicode":    "ünicode",
	} {
		if got := lowerName(in); got != want {
			t.Errorf("lowerName(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestApp runs the tool over testdata/app/in: the -v report must match
// report.golden and the rewritten tree must match testdata/app/want.
func TestApp(t *testing.T) {
	const caseDir = "testdata/app"
	dir := t.TempDir()
	copyTree(t, filepath.Join(caseDir, "in"), dir)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-v", "-C", dir}, &stdout, &stderr); code != 0 {
		t.Fatalf("report: exit %d: %s", code, stderr.String())
	}
	golden(t, filepath.Join(caseDir, "report.golden"), stdout.String())

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-w", "-C", dir}, &stdout, &stderr); code != 0 {
		t.Fatalf("write: exit %d: %s", code, stderr.String())
	}
	got := readTree(t, dir)
	want := filepath.Join(caseDir, "want")
	if *update {
		os.RemoveAll(want)
		copyTree(t, dir, want)
		return
	}
	if diff := cmp.Diff(readTree(t, want), got); diff != "" {
		t.Errorf("rewritten tree mismatch (-want +got):\n%s", diff)
	}

	// a second run finds nothing more to do
	stdout.Reset()
	if code := run([]string{"-C", dir}, &stdout, &stderr); code != 0 {
		t.Fatalf("rerun: exit %d", code)
	}
	if stdout.Len() != 0 {
		t.Errorf("rerun proposed more renames:\n%s", stdout.String())
	}
}

// TestPattern limits the considered packages without narrowing where
// references are collected.
func TestPattern(t *testing.T) {
	dir := t.TempDir()
	copyTree(t, "testdata/app/in", dir)
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"./api"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	want := "api/api.go:13:5: var example.com/app/api.NotUsed -> notUsed (0 refs)\n"
	if diff := cmp.Diff(want, stdout.String()); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
}

// TestIgnore excludes a package tree from rewriting while its references
// keep counting: lib's symbols stay, and api.NotUsed (outside the tree)
// is still proposed.
func TestIgnore(t *testing.T) {
	dir := t.TempDir()
	copyTree(t, "testdata/app/in", dir)
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-v", "-ignore", "./lib/...", "-ignore", "./cmd/..."}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	var proposed []string
	for _, line := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
		if !strings.Contains(line, ": keep ") {
			proposed = append(proposed, line)
		}
	}
	want := []string{"api/api.go:13:5: var example.com/app/api.NotUsed -> notUsed (0 refs)"}
	if diff := cmp.Diff(want, proposed); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
	if !strings.Contains(stdout.String(), "keep func example.com/app/lib.Unused: in a package excluded by -ignore") {
		t.Errorf("lib.Unused should be reported as ignored:\n%s", stdout.String())
	}
	// references from an ignored package still keep what they use
	if !strings.Contains(stdout.String(), "keep func example.com/app/lib.Used: used by") {
		t.Errorf("lib.Used should keep its use reason:\n%s", stdout.String())
	}
}

// TestIgnoreName excludes the symbols whose name matches a regexp from
// rewriting, package by package: lib.NewClient stays exported, while
// lib.Unused is still proposed.
func TestIgnoreName(t *testing.T) {
	dir := t.TempDir()
	copyTree(t, "testdata/app/in", dir)
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-v", "-ignore-name", `^(New|With)`}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `keep func example.com/app/lib.NewClient: matched -ignore-name ^(New|With)`) {
		t.Errorf("lib.NewClient should be reported as ignored by name:\n%s", stdout.String())
	}
	if strings.Contains(stdout.String(), "lib.NewClient ->") {
		t.Errorf("lib.NewClient should not be proposed:\n%s", stdout.String())
	}
	if !strings.Contains(stdout.String(), "lib.Unused -> unused") {
		t.Errorf("lib.Unused should still be proposed:\n%s", stdout.String())
	}
	// -w must not rewrite an ignored symbol's declaration or references
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-w", "-ignore-name", `^(New|With)`}, &stdout, &stderr); code != 0 {
		t.Fatalf("write: exit %d: %s", code, stderr.String())
	}
	src, err := os.ReadFile(filepath.Join(dir, "lib", "lib.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "func NewClient(") {
		t.Errorf("NewClient should keep its name after -w:\n%s", src)
	}
}

// TestEnum keeps enum-like types and their constants with -enum, in
// every shape enumMembers recognises, and nothing else.
func TestEnum(t *testing.T) {
	dir := t.TempDir()
	copyTree(t, "testdata/app/in", dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-v", "-enum", "-C", dir, filepath.Join(dir, "lib")}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	var got []string
	for _, line := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
		if strings.Contains(line, "(-enum)") {
			_, rest, _ := strings.Cut(line, "example.com/app/lib.")
			got = append(got, rest)
		}
	}
	want := []string{
		"AdAccountType: an enum type (-enum)",
		"AdAccountTypeGoogle: a value of the enum AdAccountType (-enum)",
		"AdAccountTypeFacebook: a value of the enum AdAccountType (-enum)",
		"Weekday: an enum type (-enum)",
		"Sunday: a value of the enum Weekday (-enum)",
		"Monday: a value of the enum Weekday (-enum)",
		"Tuesday: a value of the enum Weekday (-enum)",
		"Unit: an enum type (-enum)",
		"Nano: a value of the enum Unit (-enum)",
		"Micro: a value of the enum Unit (-enum)",
		"Milli: a value of the enum Unit (-enum)",
		"Mode: an enum type (-enum)",
		"ModeA: a value of the enum Mode (-enum)",
		"ModeB: a value of the enum Mode (-enum)",
		"Level: an enum type (-enum)",
		"LevelLow: a value of the enum Level (-enum)",
		"LevelHigh: a value of the enum Level (-enum)",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("(-want +got):\n%s\nfull output:\n%s", diff, stdout.String())
	}
}

// TestNoNested shows what -nested=false gives up: a reference from a
// nested module no longer keeps the symbol.
func TestNoNested(t *testing.T) {
	dir := t.TempDir()
	copyTree(t, "testdata/app/in", dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-nested=false", "-C", dir, filepath.Join(dir, "api")}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "api.NestedUsed -> nestedUsed") {
		t.Errorf("NestedUsed should be proposed without -nested:\n%s", stdout.String())
	}
}

func golden(t *testing.T, path, got string) {
	t.Helper()
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(string(want), got); diff != "" {
		t.Errorf("%s mismatch (-want +got):\n%s", path, diff)
	}
}

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		dst := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func readTree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		out[filepath.ToSlash(rel)] = string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
