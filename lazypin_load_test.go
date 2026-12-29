package minigo

import (
	"context"
	"os"
	"slices"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/resolve"
)

// locateLog records the import paths a run locates. Locating a package reads
// the header of every file in its directory, which for runtime costs more
// than running a small script.
type locateLog struct {
	resolve.Resolver
	mu    sync.Mutex
	paths []string
}

func (l *locateLog) Locate(ctx context.Context, fromDir, importPath string) (*resolve.PackageMeta, error) {
	l.mu.Lock()
	l.paths = append(l.paths, importPath)
	l.mu.Unlock()
	return l.Resolver.Locate(ctx, fromDir, importPath)
}

func (l *locateLog) located() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := slices.Clone(l.paths)
	slices.Sort(out)
	return slices.Compact(out)
}

func newLocateLogEngine(dir string, opts ...Option) (*Engine, *locateLog) {
	e := NewEngine(dir, opts...)
	l := &locateLog{Resolver: e.resolver}
	return e.WithResolver(l), l
}

// TestLazyBoundInstall pins that importing a bound package reads no Go
// source: neither its own nor that of a package its types alias (os.FileMode
// is io/fs's).
func TestLazyBoundInstall(t *testing.T) {
	for _, path := range NewEngine(".").pending.Paths() {
		t.Run(path, func(t *testing.T) {
			e, log := newLocateLogEngine(".")
			if _, err := e.Package(context.Background(), path); err != nil {
				t.Fatalf("Package: %v", err)
			}
			if diff := cmp.Diff([]string(nil), log.located()); diff != "" {
				t.Errorf("located packages (-want +got):\n%s", diff)
			}
		})
	}
}

// TestLazyImportNames pins when an unaliased import is asked for the name in
// its package clause.
func TestLazyImportNames(t *testing.T) {
	const (
		dir       = "./testdata/lazypin/names"
		namesPath = "github.com/podhmo/minigo/testdata/lazypin/names"
	)
	for _, mode := range lazyModes() {
		t.Run(mode.name+"/package-variable", func(t *testing.T) {
			e, log := newLocateLogEngine(".", mode.opts...)
			requireRunIn(t, e, dir, "PackageVar", int64(2))
			pkg := requireBuiltPackage(t, e, namesPath)
			requireImportNameNotProbed(t, pkg, "runtime")
			requireImportNameNotProbed(t, pkg, lazyOddNamePath)
			if diff := cmp.Diff([]string(nil), log.located()); diff != "" {
				t.Errorf("located packages (-want +got):\n%s", diff)
			}
		})
		// A bound package's name is known without its source.
		t.Run(mode.name+"/bound-before-real-name", func(t *testing.T) {
			e, log := newLocateLogEngine(".", mode.opts...)
			requireRunIn(t, e, dir, "RealName", int64(0))
			requireReach(t, e, lazyOddNamePath, reachIndexed)
			if diff := cmp.Diff([]string{lazyOddNamePath}, log.located()); diff != "" {
				t.Errorf("located packages (-want +got):\n%s", diff)
			}
		})
	}
}

// TestLazyStdlibLocatesOnlyWhatItLoads runs small uses of standard packages
// that are interpreted from source. Every package they locate must also be
// loaded: one that is only located was read for nothing.
func TestLazyStdlibLocatesOnlyWhatItLoads(t *testing.T) {
	cases := []struct{ name, src string }{
		{"flag", `package main

import "flag"

func Use() int { return flag.NArg() - flag.NArg() }
`},
		{"log", `package main

import "log"

func Use() int { return len(log.Prefix()) }
`},
		{"log_slog", `package main

import "log/slog"

func Use() int { return int(slog.LevelInfo) }
`},
		{"net_http", `package main

import "net/http"

func Use() int { return len(http.StatusText(0)) }
`},
	}
	for _, mode := range lazyModes() {
		for _, tc := range cases {
			t.Run(mode.name+"/"+tc.name, func(t *testing.T) {
				dir := t.TempDir()
				if err := os.CopyFS(dir, fstest.MapFS{
					"go.mod":  {Data: []byte("module example.com/use\n\ngo 1.24\n")},
					"main.go": {Data: []byte(tc.src)},
				}); err != nil {
					t.Fatal(err)
				}
				e, log := newLocateLogEngine(dir, mode.opts...)
				requireRunIn(t, e, dir, "Use", int64(0))
				var unused []string
				for _, path := range log.located() {
					if p, ok := builtPackage(e, path); !ok || runtime.ConcreteIndex(p.Index) == nil {
						unused = append(unused, path)
					}
				}
				if diff := cmp.Diff([]string(nil), unused); diff != "" {
					t.Errorf("packages located but not loaded (-want +got):\n%s", diff)
				}
			})
		}
	}
}
