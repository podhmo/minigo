package minigo

// P2-12: bound packages build on first use, not at engine construction.

import (
	"context"
	"sync"
	"testing"

	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
)

// TestBoundInstallIsLazy pins that a registered stdlib path stays
// uninstalled until a lookup touches it: the names registry reports the
// path as bound from construction, but e.pkgs only gains the package
// after BoundOf (the first use) runs its installer.
func TestBoundInstallIsLazy(t *testing.T) {
	e := NewEngine(".")
	if !e.registered("time") {
		t.Fatal("time is not registered")
	}
	if e.pkgs["time"] != nil {
		t.Fatal("time was installed eagerly")
	}
	if p := e.BoundOf("time"); p == nil {
		t.Fatal("BoundOf(time) after lazy install = nil")
	}
	if e.pkgs["time"] == nil {
		t.Fatal("time missing from e.pkgs after BoundOf")
	}
}

// TestBoundInstallViaHostEntry pins the hostTwin route: the typedef
// lookup entry installs the registered path on first use even when the
// script never imported it.
func TestBoundInstallViaHostEntry(t *testing.T) {
	e := NewEngine(".")
	if e.pkgs["time"] != nil {
		t.Fatal("time was installed eagerly")
	}
	p := e.hostPackageOf("time")
	if p == nil {
		t.Fatal("hostPackageOf(time) = nil after install")
	}
	if _, ok := p.Globals.Get("Time"); !ok {
		t.Fatal("time bound table is empty")
	}
}

// TestBoundPackagesListsPending pins that BoundPackages reports a
// registered path even while its table is still unbuilt.
func TestBoundPackagesListsPending(t *testing.T) {
	e := NewEngine(".")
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
	e := NewEngine(".")
	for _, path := range []string{
		"minigo.dev/host",
		"minigo.dev/inspect",
		"minigo.dev/importmanager",
	} {
		if e.registered(path) {
			t.Errorf("%s is still registered", path)
		}
		if p := e.BoundOf(path); p != nil {
			t.Errorf("BoundOf(%s) = %v, want nil", path, p)
		}
	}
}

// TestExplicitBindWinsOverLazy pins that an explicit Bind of a
// registered path survives the lazy installer.
func TestExplicitBindWinsOverLazy(t *testing.T) {
	e := NewEngine(".")
	e.Bind("github.com/podhmo/minigo/host", map[string]runtime.Value{"Mine": int64(1)})
	mine := e.BoundOf("github.com/podhmo/minigo/host")
	if _, ok := mine.Globals.Get("Mine"); !ok {
		t.Fatal("explicit bind clobbered by the lazy install")
	}
}

// TestBoundQueryKeepsSourceCache pins that a bound query still reports
// the bound table while a source-built package keeps answering loads
// from e.pkgs (a ModeSource load keeps its globals' state).
func TestBoundQueryKeepsSourceCache(t *testing.T) {
	e := NewEngine(".")
	src := &runtime.Package{Path: "time", Name: "time", PackageImage: runtime.PackageImage{Index: &index.Index{}}}
	e.mu.Lock()
	e.pkgs["time"] = src
	e.mu.Unlock()
	if p := e.BoundOf("time"); p == nil {
		t.Fatal("BoundOf lost the bound table")
	}
	e.mu.Lock()
	got := e.pkgs["time"]
	e.mu.Unlock()
	if got != src {
		t.Fatal("source-built package clobbered by the bound install")
	}
}

// TestDirRefInstallsBound pins that a directory ref resolving to a
// bound module path answers the bound package, not the source stub.
func TestDirRefInstallsBound(t *testing.T) {
	e := NewEngine(".")
	p, err := e.Package(context.Background(), "./host")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := p.Globals.Get("Args"); !ok {
		t.Fatal("./host did not answer the bound host package")
	}
}

// TestConcurrentSourceAndBoundQuery exercises the registered/bound
// reads against concurrent installs; run under -race to flag map races.
func TestConcurrentSourceAndBoundQuery(t *testing.T) {
	e := NewEngine(".")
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
	e := NewEngine(".", WithHostPolicy(func(path, name string) bool {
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
	e := NewEngine(".")
	parent := e.BoundOf("os")
	s := e.NewSession()
	if child := s.BoundOf("os"); child == parent {
		t.Fatal("the session answered the parent's os package")
	}
}

// TestTemplateFuncMapPerSession pins the FuncMap typedef's ownership:
// every session builds its own *runtime.TypeDef (installbound.go), so
// binding text/template in one engine can never leave another engine's
// typedef pointing at the first engine's package (root TODO, S6).
func TestTemplateFuncMapPerSession(t *testing.T) {
	e1 := NewEngine(".")
	e2 := NewEngine(".")
	td1a, td1b := e1.templateFuncMap(), e1.templateFuncMap()
	td2 := e2.templateFuncMap()
	if td1a != td1b {
		t.Fatal("templateFuncMap is not stable within a session")
	}
	if td1a == td2 {
		t.Fatal("templateFuncMap typedefs are shared across sessions")
	}
}
