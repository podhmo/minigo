package integrationtest

import (
	"context"
	"strings"
	"testing"

	hf "github.com/podhmo/minigo/integrationtest/hostseqiface"
	"github.com/podhmo/minigo/internal/runtime"
)

type taskImpl struct{}

func (*taskImpl) Run() hf.Task[[]interface{ hf.Base }] { return nil }

type nextImpl struct{}

func (*nextImpl) Run() hf.Next[string] { return nil }

// Issue #1588: interface-containing type arguments must compare exactly at
// host signature boundaries in both directions.
func TestHostSigRepro(t *testing.T) {
	e := newEngine(t)
	e.Bind("example.com/host", map[string]runtime.Value{
		"Task": &runtime.GoValue{V: func() *taskImpl { return &taskImpl{} }},
		"Next": &runtime.GoValue{V: func() *nextImpl { return &nextImpl{} }},
		"G":    &runtime.GoValue{V: func() *hf.CorrectGStr { return &hf.CorrectGStr{} }},
	})
	for _, fn := range []string{"SameTask", "SameOddTask"} {
		got, err := e.Run(context.Background(), "../testdata/hostsigrepro", fn)
		if err != nil || got != "ok" {
			t.Errorf("%s: want success, got %v, %v", fn, got, err)
		}
	}
	for _, fn := range []string{"WrongNext", "WrongG", "WrongRecursiveTask"} {
		got, err := e.Run(context.Background(), "../testdata/hostsigrepro", fn)
		if err == nil || !strings.Contains(err.Error(), "cannot use") {
			t.Errorf("%s: want cannot use, got %v, %v", fn, got, err)
		}
	}
}

func runHostSigLazy(t *testing.T, fn string) *runtime.Package {
	t.Helper()
	e := newEngine(t)
	e.Bind("example.com/host", map[string]runtime.Value{
		"Task": &runtime.GoValue{V: func() *taskImpl { return &taskImpl{} }},
	})
	got, err := e.Run(context.Background(), "../testdata/hostsigrepro", fn)
	if err != nil || got != "ok" {
		t.Fatalf("Run(%s): got %v, %v", fn, got, err)
	}
	pkg, err := e.Package(context.Background(), "../testdata/hostsigrepro")
	if err != nil {
		t.Fatalf("Package: %v", err)
	}
	return pkg
}

func peekHostSigImport(t *testing.T, pkg *runtime.Package, path string) (materialized, nameProbed bool) {
	t.Helper()
	found := false
	for _, refs := range pkg.Imports {
		for _, ref := range refs {
			if ref.Path != path {
				continue
			}
			found = true
			if _, done := runtime.PeekImport(ref); done {
				materialized = true
			}
			if _, done := runtime.PeekImportPackageName(ref); done {
				nameProbed = true
			}
		}
	}
	if !found {
		t.Fatalf("package %s has no import ref for %s", pkg.Path, path)
	}
	return materialized, nameProbed
}

// Flattening an embedded interface inside a type argument may materialize
// the embedded type's own package, but must not scan or load the file's
// unrelated imports. An explicitly aliased interface import needs no
// real-name probes at all.
func TestHostSigIfaceSpellingLeavesUnusedImportsLazy(t *testing.T) {
	pkg := runHostSigLazy(t, "SameTask")
	const lazyboom = "github.com/podhmo/minigo/testdata/lazyboom"
	materialized, nameProbed := peekHostSigImport(t, pkg, lazyboom)
	if materialized {
		t.Errorf("unused import %s was materialized", lazyboom)
	}
	if nameProbed {
		t.Errorf("unused import %s package name was probed", lazyboom)
	}
}

// A qualifier bound by the imported package's clause name (oddpkg, not the
// oddname directory) requires real-name probes of unaliased candidates, but
// only the matching candidate may be materialized.
func TestHostSigIfaceSpellingRealNameImportStaysSelective(t *testing.T) {
	pkg := runHostSigLazy(t, "SameOddTask")
	const lazyboom = "github.com/podhmo/minigo/testdata/lazyboom"
	if materialized, _ := peekHostSigImport(t, pkg, lazyboom); materialized {
		t.Errorf("unused import %s was materialized", lazyboom)
	}
	const oddname = "github.com/podhmo/minigo/testdata/lazypin/oddname"
	if materialized, _ := peekHostSigImport(t, pkg, oddname); !materialized {
		t.Errorf("embedded interface import %s was not materialized", oddname)
	}
}
