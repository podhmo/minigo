package integrationtest

// Public-API coverage for lazy bound-package installation. Implementation
// registry/cache invariants stay in the root package's installbound_test.go.

import (
	"context"
	"sync"
	"testing"

	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/runtime"
)

// TestBoundPackagesListsPending pins that BoundPackages reports a
// registered path even while its table is still unbuilt.
func TestBoundPackagesListsPending(t *testing.T) {
	e := minigo.NewEngine(".")
	found := false
	for _, p := range e.BoundPackages() {
		if p == "time" {
			found = true
		}
	}
	if !found {
		t.Fatal("BoundPackages missing registered (pending) path time")
	}
}

// TestMinigoDevPseudoPathsAreNotBound pins the #1511 removal: scripts
// must use the real module paths, not the former minigo.dev aliases.
func TestMinigoDevPseudoPathsAreNotBound(t *testing.T) {
	e := minigo.NewEngine(".")
	for _, path := range []string{
		"minigo.dev/host",
		"minigo.dev/inspect",
		"minigo.dev/importmanager",
	} {
		if p := e.BoundOf(path); p != nil {
			t.Errorf("BoundOf(%s) = %v, want nil", path, p)
		}
		if names, ok := e.BoundSymbols(path); ok || len(names) != 0 {
			t.Errorf("BoundSymbols(%s) = %v, %v, want not bound", path, names, ok)
		}
	}
}

// TestExplicitBindWinsOverLazy pins that an explicit Bind of a
// registered path survives the lazy installer.
func TestExplicitBindWinsOverLazy(t *testing.T) {
	e := minigo.NewEngine(".")
	e.Bind("github.com/podhmo/minigo/host", map[string]runtime.Value{"Mine": int64(1)})
	mine := e.BoundOf("github.com/podhmo/minigo/host")
	if _, ok := mine.Globals.Get("Mine"); !ok {
		t.Fatal("explicit bind clobbered by the lazy install")
	}
}

// TestDirRefInstallsBound pins that a directory ref resolving to a
// bound module path answers the bound package, not the source stub.
func TestDirRefInstallsBound(t *testing.T) {
	e := minigo.NewEngine(".")
	p, err := e.Package(context.Background(), "../host")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := p.Globals.Get("Args"); !ok {
		t.Fatal("../host did not answer the bound host package")
	}
}

// TestConcurrentSourceAndBoundQuery exercises the registered/bound
// reads against concurrent installs; run under -race to flag map races.
func TestConcurrentSourceAndBoundQuery(t *testing.T) {
	e := minigo.NewEngine(".")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if i%2 == 0 {
				_, _ = e.SourceOf(context.Background(), "strings")
			} else {
				_, _ = e.Package(context.Background(), "strings")
			}
		}(i)
	}
	wg.Wait()
}

// TestExplicitBindWinsDuringLazyInstall is the regression reported on
// #1149's review: bindBound checked names and published in two
// critical sections, so an explicit Bind landing between them was
// overwritten by the default table. The host policy pauses the lazy
// build mid-table so the explicit Bind provably lands in the window.
func TestExplicitBindWinsDuringLazyInstall(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	e := minigo.NewEngine(".", minigo.WithHostPolicy(func(path, name string) bool {
		// block on a symbol only the lazy table carries so the
		// explicit Bind's own hostPolicy call does not pause
		if path == "html" && name == "EscapeString" {
			once.Do(func() { close(started) })
			<-release
		}
		return true
	}))
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.BoundOf("html")
	}()
	<-started
	e.Bind("html", map[string]runtime.Value{"Explicit": int64(1)})
	close(release)
	<-done

	p := e.BoundOf("html")
	if _, ok := p.Globals.Get("Explicit"); !ok {
		t.Fatal("the lazy table clobbered the explicit Bind")
	}
	if _, ok := p.Globals.Get("EscapeString"); ok {
		t.Fatal("the default table won over the explicit Bind")
	}
}

// TestSessionLazyInstallBindsItsOwnTable pins that a session builds its
// own lazy tables: NewSession copies the parent's bound registry, but a
// path still pending in the session must not take the parent's package —
// its builtins close over the parent engine, so e.g. the session's
// os.Chdir would move the parent's virtual cwd.
func TestSessionLazyInstallBindsItsOwnTable(t *testing.T) {
	e := minigo.NewEngine(".")
	parent := e.BoundOf("os")
	s := e.NewSession()
	if child := s.BoundOf("os"); child == parent {
		t.Fatal("the session answered the parent's os package")
	}
}
