package minigo

import (
	"context"
	"go/token"
	"os"
	"path/filepath"
	"testing"

	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/source"
	"github.com/podhmo/minigo/internal/testutil"
)

// BenchmarkReloadStages splits the per-fork reload into its pipeline
// stages: resolver locate, syntax parse, index build, and the init
// chunk compile that a first call triggers.
func BenchmarkReloadStages(b *testing.B) {
	dir := b.TempDir()
	testutil.WriteMultiFilePackage(b, dir, 12, 20)
	base := NewEngine(dir)
	ctx := context.Background()

	meta, err := base.resolver.LocateDir(ctx, dir)
	if err != nil {
		b.Fatal(err)
	}

	b.Run("LocateDir", func(b *testing.B) {
		for b.Loop() {
			if _, err := base.resolver.LocateDir(ctx, dir); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Parse", func(b *testing.B) {
		for b.Loop() {
			fset := token.NewFileSet()
			if _, _, err := source.ParsePackageFiles(fset, meta.GoFiles); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Index", func(b *testing.B) {
		fset := token.NewFileSet()
		files, _, err := source.ParsePackageFiles(fset, meta.GoFiles)
		if err != nil {
			b.Fatal(err)
		}
		b.ResetTimer()
		for b.Loop() {
			s := base.NewSession()
			p := s.newPackage(meta.ImportPath, meta.Name, meta.Dir)
			if err := s.indexFiles(p, files, false); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Session", func(b *testing.B) {
		for b.Loop() {
			_ = base.NewSession()
		}
	})
}

// TestSessionForkSeesEdits verifies the parse cache's invalidation
// contract: two sessions forked from one base share an unchanged
// file's *syntax.File, and a file rewritten on disk is re-parsed so the
// next session's call observes the new code — never the old.
func TestSessionForkSeesEdits(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "v.go")
	write := func(body string) {
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("package p\nfunc V() int { return 1 }\n")

	base := NewEngine(dir)
	ctx := context.Background()

	load := func(s *Engine) *runtime.Package {
		t.Helper()
		p, err := s.Package(ctx, dir)
		if err != nil {
			t.Fatalf("Package: %v", err)
		}
		return p
	}

	s1 := base.NewSession()
	p1 := load(s1)
	s2 := base.NewSession()
	p2 := load(s2)
	if p1.Files[0] != p2.Files[0] {
		t.Fatal("unchanged file must share its *syntax.File across sessions")
	}
	if v, err := s2.Call(ctx, p2, "V"); err != nil || v != int64(1) {
		t.Fatalf("Call before edit: %v, %v", v, err)
	}

	// an edit invalidates by content hash: the new session re-parses
	// the changed file and runs the new code.
	write("package p\nfunc V() int { return 2 }\n")
	s3 := base.NewSession()
	p3 := load(s3)
	if p3.Files[0] == p1.Files[0] {
		t.Fatal("edited file must be re-parsed, not served from cache")
	}
	if v, err := s3.Call(ctx, p3, "V"); err != nil || v != int64(2) {
		t.Fatalf("Call after edit: %v, %v, want 2", v, err)
	}
}

// TestSessionForkArrayLenFold covers the runtime's process-global
// array-length fold table: it is keyed by the *ast.ArrayType node, so
// a `[N]int` node shared across sessions would keep the length folded
// under the first session's const values even after the const's file
// is edited. Files containing such types skip the shared parse cache
// entirely, and this test proves the new session folds anew.
func TestSessionForkArrayLenFold(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("const.go", "package p\nconst N = 3\n")
	write("arr.go", "package p\nvar Arr [N]int\nfunc Size() int { return len(Arr) }\n")

	base := NewEngine(dir)
	ctx := context.Background()

	size := func(s *Engine) int64 {
		t.Helper()
		p, err := s.Package(ctx, dir)
		if err != nil {
			t.Fatalf("Package: %v", err)
		}
		v, err := s.Call(ctx, p, "Size")
		if err != nil {
			t.Fatalf("Call: %v", err)
		}
		return v.(int64)
	}

	if got := size(base.NewSession()); got != 3 {
		t.Fatalf("first load: Size = %d, want 3", got)
	}
	write("const.go", "package p\nconst N = 5\n")
	if got := size(base.NewSession()); got != 5 {
		t.Fatalf("after editing the const file: Size = %d, want 5 (stale array-length fold)", got)
	}

	// the refold path re-parses at the registered Pos range — the
	// shared FileSet must not grow on repeated loads.
	fcount := func() int {
		n := 0
		base.fset.Iterate(func(*token.File) bool { n++; return true })
		return n
	}
	count := fcount()
	for range 3 {
		if got := size(base.NewSession()); got != 5 {
			t.Fatalf("reload: Size = %d, want 5", got)
		}
	}
	if got := fcount(); got != count {
		t.Fatalf("FileSet grew on refold loads: %d -> %d", count, got)
	}
}
