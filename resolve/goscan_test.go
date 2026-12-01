package resolve_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/pkg/locator"
	"github.com/podhmo/minigo/resolve"
)

// A cyclic replace graph is "found but broken", not a miss: Locate
// surfaces the configuration error without the ErrUnresolved mark, so
// the Lookup* soft loaders propagate it instead of answering nil.
func TestLocateBrokenReplaceGraph(t *testing.T) {
	dir := t.TempDir()
	gomod := `module cycmod

go 1.24

require example.com/a v0.0.0
require example.com/b v0.0.0

replace example.com/a => example.com/b v0.0.0
replace example.com/b => example.com/a v0.0.0
`
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0644); err != nil {
		t.Fatal(err)
	}
	r, err := resolve.NewGoScanResolver(dir, resolve.BuildConfig{})
	if err != nil {
		t.Fatalf("NewGoScanResolver: %v", err)
	}
	_, err = r.Locate(context.Background(), "", "example.com/a")
	if err == nil {
		t.Fatal("Locate: want error for the cyclic replace graph, got nil")
	}
	if errors.Is(err, resolve.ErrUnresolved) {
		t.Errorf("Locate: a broken graph must not carry ErrUnresolved: %v", err)
	}
	if !errors.Is(err, locator.ErrBrokenConfig) {
		t.Errorf("Locate: want ErrBrokenConfig in the chain, got %v", err)
	}

	// control: a plain miss still carries ErrUnresolved.
	if _, err := r.Locate(context.Background(), "", "example.com/nothing"); !errors.Is(err, resolve.ErrUnresolved) {
		t.Errorf("Locate(miss): want ErrUnresolved, got %v", err)
	}
}

func TestLocateDirNestedModuleUsesAnchorModule(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"go.mod":      "module example.com/outer\n\ngo 1.24\n",
		"sub/go.mod":  "module example.com/inner\n\ngo 1.24\n",
		"sub/main.go": "package main\n",
		"outer.go":    "package outer\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	r, err := resolve.NewGoScanResolver(root, resolve.BuildConfig{})
	if err != nil {
		t.Fatalf("NewGoScanResolver: %v", err)
	}
	meta, err := r.LocateDir(context.Background(), sub)
	if err != nil {
		t.Fatalf("LocateDir: %v", err)
	}
	if diff := cmp.Diff("example.com/outer/sub", meta.ImportPath); diff != "" {
		t.Errorf("outer-anchored import path mismatch (-want +got):\n%s", diff)
	}

	inner, err := resolve.NewGoScanResolver(sub, resolve.BuildConfig{})
	if err != nil {
		t.Fatalf("NewGoScanResolver(inner): %v", err)
	}
	meta, err = inner.LocateDir(context.Background(), sub)
	if err != nil {
		t.Fatalf("LocateDir from the owning module: %v", err)
	}
	if diff := cmp.Diff("example.com/inner", meta.ImportPath); diff != "" {
		t.Errorf("inner module import path mismatch (-want +got):\n%s", diff)
	}
}

func TestGoScanResolverWithGOROOT(t *testing.T) {
	start := t.TempDir()
	goRoot := t.TempDir()
	fmtDir := filepath.Join(goRoot, "src", "fmt")
	if err := os.MkdirAll(fmtDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fmtDir, "fmt.go"), []byte("package fmt\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := resolve.NewGoScanResolver(start, resolve.BuildConfig{}, resolve.WithGOROOT(goRoot))
	if err != nil {
		t.Fatalf("NewGoScanResolver: %v", err)
	}
	meta, err := r.Locate(context.Background(), "", "fmt")
	if err != nil {
		t.Fatalf("Locate: %v", err)
	}
	if diff := cmp.Diff(fmtDir, meta.Dir); diff != "" {
		t.Errorf("fmt dir mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(true, meta.Standard); diff != "" {
		t.Errorf("standard mismatch (-want +got):\n%s", diff)
	}
}
