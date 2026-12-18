package integrationtest

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/podhmo/minigo"
)

func TestResolverInitErrorDoesNotPanic(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	e := minigo.NewEngine(dir)
	_, err := e.Package(context.Background(), filepath.Join(dir, "main.go"))
	if err == nil {
		t.Fatal("Package: want a controlled resolver initialization error, got nil")
	}
	got := err.Error()
	for _, want := range []string{"resolver initialization failed", "creating locator"} {
		if !strings.Contains(got, want) {
			t.Errorf("Package error missing %q:\n%s", want, got)
		}
	}
}
