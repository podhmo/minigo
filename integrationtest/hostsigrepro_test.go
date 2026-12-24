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
	for _, fn := range []string{"SameTask", "WrongNext", "WrongG", "WrongRecursiveTask"} {
		got, err := e.Run(context.Background(), "../testdata/hostsigrepro", fn)
		if fn == "SameTask" {
			if err != nil || got != "ok" {
				t.Errorf("%s: want success, got %v, %v", fn, got, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), "cannot use") {
			t.Errorf("%s: want cannot use, got %v, %v", fn, got, err)
		}
	}
}

// Flattening an embedded interface inside a type argument may materialize
// the embedded type's own package, but must not scan or load the file's
// unrelated imports.
func TestHostSigIfaceSpellingLeavesUnusedImportsLazy(t *testing.T) {
	e := newEngine(t)
	e.Bind("example.com/host", map[string]runtime.Value{
		"Task": &runtime.GoValue{V: func() *taskImpl { return &taskImpl{} }},
	})
	got, err := e.Run(context.Background(), "../testdata/hostsigrepro", "SameTask")
	if err != nil || got != "ok" {
		t.Fatalf("Run(SameTask): got %v, %v", got, err)
	}
	pkg, err := e.Package(context.Background(), "../testdata/hostsigrepro")
	if err != nil {
		t.Fatalf("Package: %v", err)
	}
	const lazyboom = "github.com/podhmo/minigo/testdata/lazyboom"
	found := false
	for _, refs := range pkg.Imports {
		for _, ref := range refs {
			if ref.Path != lazyboom {
				continue
			}
			found = true
			if _, done := runtime.PeekImport(ref); done {
				t.Errorf("unused import %s was materialized", lazyboom)
			}
		}
	}
	if !found {
		t.Fatalf("package %s has no import ref for %s", pkg.Path, lazyboom)
	}
}
