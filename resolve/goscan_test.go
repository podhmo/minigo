package resolve_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/pkg/locator"
	"github.com/podhmo/minigo/resolve"
)

func writeTestFiles(t *testing.T, root string, files map[string]string) {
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

func newTestResolver(t *testing.T, root string) *resolve.GoScanResolver {
	t.Helper()
	r, err := resolve.NewGoScanResolver(root, resolve.BuildConfig{})
	if err != nil {
		t.Fatalf("NewGoScanResolver: %v", err)
	}
	return r
}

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

func TestLocateNestedModuleRefsRejected(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	writeTestFiles(t, root, map[string]string{
		"go.mod":         "module example.com/outer\n\ngo 1.24\n",
		"sub/go.mod":     "module example.com/inner\n\ngo 1.24\n",
		"sub/main.go":    "package main\n",
		"sub/lib/lib.go": "package lib\n",
		"outer.go":       "package outer\n",
	})

	r := newTestResolver(t, root)
	for _, dir := range []string{sub, filepath.Join(sub, "lib")} {
		_, err := r.LocateDir(context.Background(), dir)
		if err == nil || !strings.Contains(err.Error(), "directory refs do not retarget the module context") {
			t.Errorf("LocateDir(%s): want nested-module rejection, got %v", dir, err)
		}
	}
	if _, err := r.Locate(context.Background(), "", "example.com/outer/sub"); err == nil || !strings.Contains(err.Error(), "does not contain package") {
		t.Errorf("Locate(parent spelling): want nested-module rejection, got %v", err)
	} else {
		if !errors.Is(err, locator.ErrNestedModule) {
			t.Errorf("Locate(parent spelling): want ErrNestedModule in the chain, got %v", err)
		}
		if errors.Is(err, resolve.ErrUnresolved) {
			t.Errorf("Locate(parent spelling): a rejected nested module must not be a miss: %v", err)
		}
	}

	meta, err := r.LocateDir(context.Background(), filepath.Join(sub, "main.go"))
	if err != nil {
		t.Fatalf("LocateDir(named file): %v", err)
	}
	if !strings.HasPrefix(meta.ImportPath, resolve.FileImportPrefix) {
		t.Errorf("named file import path = %q, want %s prefix", meta.ImportPath, resolve.FileImportPrefix)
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

func TestLocateNestedModuleThroughLocalReplace(t *testing.T) {
	root := t.TempDir()
	writeTestFiles(t, root, map[string]string{
		"go.mod":         "module example.com/outer\n\ngo 1.24\n\nrequire example.com/inner v0.0.0\n\nreplace example.com/inner => ./sub\n",
		"sub/go.mod":     "module example.com/inner\n\ngo 1.24\n",
		"sub/lib/lib.go": "package lib\n",
	})

	r := newTestResolver(t, root)
	meta, err := r.Locate(context.Background(), "", "example.com/inner/lib")
	if err != nil {
		t.Fatalf("Locate through local replace: %v", err)
	}
	if diff := cmp.Diff(filepath.Join(root, "sub", "lib"), meta.Dir); diff != "" {
		t.Errorf("replacement package dir mismatch (-want +got):\n%s", diff)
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

func TestCheckPathSymlinkResolution(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	t.Chdir(root)
	cfg := resolve.BuildConfig{AllowedRoots: []string{root}}
	for link, target := range map[string]string{
		"dir":   outside,
		"file":  filepath.Join(outside, "new"),
		"local": "missing",
	} {
		if err := os.Symlink(target, link); err != nil {
			t.Skip(err)
		}
	}
	for _, path := range []string{"dir/../new", filepath.Join(root, "file")} {
		if cfg.CheckPath(path) == nil {
			t.Errorf("allowed outside path %q", path)
		}
	}
	if err := cfg.CheckPath("local"); err != nil {
		t.Fatal(err)
	}
}
