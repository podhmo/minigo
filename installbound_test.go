package minigo

// P2-12: bound packages build on first use, not at engine construction.

import (
	"context"
	"io"
	"slices"
	"testing"

	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
)

type hasReader struct{}

func (*hasReader) Get() io.Reader { return nil }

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

// TestIfaceRejectDoesNotInstall pins the review-following laziness of
// host interface signature matching: rejecting a host value whose
// method signature names a package the script never imports must not
// install that package. The mismatch is decided by package path and
// type name before any twin resolution runs.
func TestIfaceRejectDoesNotInstall(t *testing.T) {
	e := NewEngine(".")
	e.Bind("example.com/host", map[string]runtime.Value{
		"NewHasReader": &runtime.GoValue{V: func() *hasReader { return &hasReader{} }},
	})
	if e.pkgs["io"] != nil {
		t.Fatal("io installed before the run")
	}
	if _, err := e.Run(context.Background(), "./testdata/installboundiface", "Pass"); err == nil {
		t.Fatal("a host value returning io.Reader must not satisfy Get() Local")
	}
	if _, err := e.Run(context.Background(), "./testdata/installboundiface", "PassAnon"); err == nil {
		t.Fatal("a host value returning io.Reader must not satisfy Get() interface{ Other() }")
	}
	if e.pkgs["io"] != nil {
		t.Fatal("the rejecting comparison installed io")
	}
}

type hostLevel int

// TestBoundScalarWithoutTypeKeepsItsIdentity: a bound value may have a
// named host type that nothing binds. reflect gives it one type, however
// the script reaches the value.
func TestBoundScalarWithoutTypeKeepsItsIdentity(t *testing.T) {
	e := NewEngine(".")
	e.Bind("example.com/host", map[string]runtime.Value{"Level": hostLevel(4)})
	got, err := e.Run(context.Background(), "./testdata/boundscalar", "Types")
	if err != nil {
		t.Fatal(err)
	}
	if want := "true minigo.hostLevel minigo.hostLevel truehostLevel"; got != want {
		t.Errorf("got %v, want %v", got, want)
	}
}

// TestPackageNameOfBoundAlias: a source-less bound package answers its
// registered name, not the import path's last element — the spelling
// layer matches unaliased qualifiers by it.
func TestPackageNameOfBoundAlias(t *testing.T) {
	e := NewEngine(".")
	e.Bind("example.com/goldmark-alert", map[string]runtime.Value{
		"Magic": &runtime.GoValue{V: func() int { return 42 }},
	}, BindAs("alert"))
	name, err := e.packageNameFrom(context.Background(), ".", "example.com/goldmark-alert")
	if err != nil {
		t.Fatal(err)
	}
	if name != "alert" {
		t.Fatalf("bound package name = %q, want alert", name)
	}
}

// TestPackageNameSourceModePastShadow: a forced source mode bypasses
// the bound shadow, so the name query answers the source package's
// clause name rather than the registered host name.
func TestPackageNameSourceModePastShadow(t *testing.T) {
	e := NewEngine(".", WithPackageModes(map[string]PackageMode{
		"github.com/podhmo/minigo/testdata/installboundiface": ModeSource,
	}))
	e.Bind("github.com/podhmo/minigo/testdata/installboundiface", map[string]runtime.Value{
		"Magic": &runtime.GoValue{V: func() int { return 42 }},
	}, BindAs("boundalias"))
	name, err := e.packageNameFrom(context.Background(), ".", "github.com/podhmo/minigo/testdata/installboundiface")
	if err != nil {
		t.Fatal(err)
	}
	if name != "main" {
		t.Fatalf("source-mode package name = %q, want main", name)
	}
}

// TestPackageNameSourceModeDuringIndexing pins the race-detector reproducer
// from #1587: a forced-source package is published before indexing so import
// cycles converge, but a concurrent name query must fall back to locating the
// package clause instead of reading the half-published index.
func TestPackageNameSourceModeDuringIndexing(t *testing.T) {
	const path = "github.com/podhmo/minigo/syntax"
	e, _, indexed := startIndexingSourcePackage(t, path)
	name, err := e.packageNameFrom(context.Background(), ".", path)
	requireIndexed(t, indexed)
	if err != nil {
		t.Fatal(err)
	}
	if name != "syntax" {
		t.Fatalf("source-mode package name = %q, want syntax", name)
	}
}

// TestLoadPathSourceModeDuringIndexing pins the companion cache read: the
// in-progress shell is already known to be a source build, so a forced-source
// load may answer it without reading Index unsynchronized or mistaking it for
// a bound shadow.
func TestLoadPathSourceModeDuringIndexing(t *testing.T) {
	const path = "github.com/podhmo/minigo/syntax"
	e, p, indexed := startIndexingSourcePackage(t, path)
	got, err := e.loadPathMode(context.Background(), ".", path, false)
	requireIndexed(t, indexed)
	if err != nil {
		t.Fatal(err)
	}
	if got != p {
		t.Fatalf("loadPathMode returned a different package while indexing: %p != %p", got, p)
	}
}

// startIndexingSourcePackage reproduces the publication window from
// buildPackage: the shell is already in the cache while indexFiles is still
// writing its source image on another goroutine.
func startIndexingSourcePackage(t *testing.T, path string) (*Engine, *runtime.Package, <-chan error) {
	t.Helper()
	e := NewEngine(".", WithPackageModes(map[string]PackageMode{path: ModeSource}))
	meta, err := e.resolver.Locate(context.Background(), ".", path)
	if err != nil {
		t.Fatal(err)
	}
	p := e.newPackage(meta.ImportPath, meta.Name, meta.Dir)
	e.mu.Lock()
	e.pkgs[path] = p
	e.mu.Unlock()

	indexed := make(chan error, 1)
	go func() { indexed <- e.indexFiles(p, nil, false) }()
	return e, p, indexed
}

func requireIndexed(t *testing.T, indexed <-chan error) {
	t.Helper()
	if err := <-indexed; err != nil {
		t.Fatal(err)
	}
}

// TestBoundSourceMemberIsLazy pins that binding encoding/json, and using
// what the host implements, does not load the package's source: only the
// options, which come from it, do.
func TestBoundSourceMemberIsLazy(t *testing.T) {
	e := NewEngine(".")
	p := e.BoundOf("encoding/json")
	if p == nil {
		t.Fatal("encoding/json is not bound")
	}
	if names, _ := e.BoundSymbols("encoding/json"); !slices.Contains(names, "DefaultOptionsV1") {
		t.Errorf("DefaultOptionsV1 is missing from the bound symbols %v", names)
	}
	if _, ok := p.Globals.Get("Marshal"); !ok {
		t.Fatal("json.Marshal is not bound")
	}
	if e.srcs["encoding/json"] != nil {
		t.Fatal("the source of encoding/json was loaded eagerly")
	}
	v, _ := p.Globals.Get("DefaultOptionsV1")
	if _, ok := v.(*runtime.Function); !ok {
		t.Fatalf("DefaultOptionsV1 is a %T, want a source function", v)
	}
	if e.srcs["encoding/json"] == nil {
		t.Fatal("DefaultOptionsV1 did not come from the source")
	}
}

// TestBoundSourceMemberInitializesItsPackage: a source function that a
// bound package serves works however the script gets hold of it. The hooks
// that make v2 report errors the v1 way are set by that source's init.
func TestBoundSourceMemberInitializesItsPackage(t *testing.T) {
	got, err := NewEngine(".").Run(context.Background(), "./testdata/boundoption", "LegacyError")
	if err != nil {
		t.Fatal(err)
	}
	if got != true {
		t.Errorf("the option did not make v2 report a v1 error")
	}
}
