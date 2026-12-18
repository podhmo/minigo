package integrationtest

// Public-API session fork checks and benchmarks. Parse-cache object
// identity and pipeline-stage instrumentation stay in the root package.

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/internal/testutil"
	"github.com/podhmo/minigo/resolve"
	"github.com/podhmo/minigo/runtime"
)

// BenchmarkSessionForkReload measures the storybook preview pattern:
// a base engine keeps its binds warm while every request forks a
// session and re-loads the same source package from scratch.
func BenchmarkSessionForkReload(b *testing.B) {
	dir := b.TempDir()
	testutil.WriteMultiFilePackage(b, dir, 12, 20)
	base := minigo.NewEngine(dir)
	ctx := context.Background()

	// warm the resolver's directory scan once so the numbers reflect
	// parse+index+init, not first-touch file listing
	if _, err := base.Package(ctx, dir); err != nil {
		b.Fatal(err)
	}

	b.Run("PackageOnly", func(b *testing.B) {
		for b.Loop() {
			s := base.NewSession()
			if _, err := s.Package(ctx, dir); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("PackageAndCall", func(b *testing.B) {
		for b.Loop() {
			s := base.NewSession()
			p, err := s.Package(ctx, dir)
			if err != nil {
				b.Fatal(err)
			}
			if _, err := s.Call(ctx, p, "Entry"); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// TestSessionForkLangChange covers the go.mod `go` directive: a cached
// *syntax.File already carries the language version it was parsed with,
// so a changed directive must re-parse instead of reusing the stale
// LangMod for CheckLang.
func TestSessionForkLangChange(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module forkpkg\n\ngo 1.20\n")
	write("v.go", "package forkpkg\nfunc V() int { return 1 }\n")

	base := minigo.NewEngine(dir)
	ctx := context.Background()

	lang := func(s *minigo.Engine) string {
		t.Helper()
		p, err := s.Package(ctx, dir)
		if err != nil {
			t.Fatalf("Package: %v", err)
		}
		return p.Files[0].LangMod
	}

	first := lang(base.NewSession())
	write("go.mod", "module forkpkg\n\ngo 1.22\n")
	got := lang(base.NewSession())
	want := resolve.ModuleLang(dir)
	if got != want || got == first {
		t.Fatalf("after go.mod change: LangMod = %q, want %q (was %q)", got, want, first)
	}
}

// TestSessionForkConcurrentLoads hammers the shared cache: sessions
// forked on many goroutines load the same package at once — the race
// detector owns the verdict.
func TestSessionForkConcurrentLoads(t *testing.T) {
	dir := t.TempDir()
	testutil.WriteMultiFilePackage(t, dir, 6, 10)
	base := minigo.NewEngine(dir)
	ctx := context.Background()

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 3 {
				s := base.NewSession()
				p, err := s.Package(ctx, dir)
				if err != nil {
					t.Errorf("Package: %v", err)
					return
				}
				if _, err := s.Call(ctx, p, "Entry"); err != nil {
					t.Errorf("Call: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

// BenchmarkInstallerFirstUse separates the lazy-installer cost the
// P2-12c move left on first use: every fresh session carries its own
// pending registry, so a new session's first import of a target path
// runs that path's Install (cold), while a repeat in the same session
// hits the installed bound package (warm). Measured per moved
// installer — stdlib lazy docs compare cold-warm-NewSession to
// attribute the delay.
func BenchmarkInstallerFirstUse(b *testing.B) {
	scripts := map[string]string{
		"html":          "package main\n\nimport \"html\"\n\nvar out string\n\nfunc main() { out = html.EscapeString(\"<a>\") }\n",
		"unicode/utf8":  "package main\n\nimport \"unicode/utf8\"\n\nvar n int\n\nfunc main() { n = utf8.RuneCountInString(\"日本語\") }\n",
		"time":          "package main\n\nimport \"time\"\n\nvar d time.Duration\n\nfunc main() { d = time.Second }\n",
		"context":       "package main\n\nimport \"context\"\n\nvar c context.Context\n\nfunc main() { c = context.Background() }\n",
		"text/template": "package main\n\nimport (\n\t\"strings\"\n\t\"text/template\"\n)\n\nvar s string\n\nfunc main() {\n\tt, _ := template.New(\"t\").Parse(\"{{.}}!\")\n\tvar w strings.Builder\n\t_ = t.Execute(&w, \"x\")\n\ts = w.String()\n}\n",
		"html/template": "package main\n\nimport \"html/template\"\n\nvar s string\n\nfunc main() { s = template.HTMLEscapeString(\"<a>\") }\n",
	}
	for name, src := range scripts {
		b.Run(name, func(b *testing.B) {
			dir := b.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644); err != nil {
				b.Fatal(err)
			}
			base := minigo.NewEngine(".")
			ctx := context.Background()
			b.Run("cold", func(b *testing.B) {
				for b.Loop() {
					s := base.NewSession()
					if _, err := s.Run(ctx, dir, "main"); err != nil {
						b.Fatal(err)
					}
				}
			})
			s := base.NewSession()
			if _, err := s.Run(ctx, dir, "main"); err != nil {
				b.Fatal(err)
			}
			b.Run("warm", func(b *testing.B) {
				for b.Loop() {
					if _, err := s.Call(ctx, mustPkg(b, s, ctx, dir), "main"); err != nil {
						b.Fatal(err)
					}
				}
			})
		})
	}
}

func mustPkg(b *testing.B, s *minigo.Engine, ctx context.Context, dir string) *runtime.Package {
	b.Helper()
	p, err := s.Package(ctx, dir)
	if err != nil {
		b.Fatal(err)
	}
	return p
}
