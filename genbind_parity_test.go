package minigo

// P2-13: the generated bind halves agree with source interpretation.

import (
	"context"
	"go/ast"
	"os"
	goruntime "runtime"
	"sort"
	"strings"
	"testing"

	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
)

// genbindPackages lists every package with a generated bind half (the
// specs in internal/cmd/genbind/table.go, in the same order).
var genbindPackages = []string{
	"encoding/hex",
	"encoding/base64",
	"crypto/md5",
	"crypto/sha1",
	"crypto/sha256",
	"crypto/sha512",
	"html",
	"path",
	"strconv",
	"unicode/utf8",
	"path/filepath",
	"net/netip",
	"unicode",
	"bytes",
	"context",
}

// genbindSkips mirrors each spec's Skip in internal/cmd/genbind — the
// source-exported members a signature-pure bind cannot carry
// (callback parameters, dst-writeback functions, io adaptors) and that
// no handwritten adapter replaces either, so the bound table
// legitimately lacks them.
var genbindSkips = map[string][]string{
	"bytes": {"ContainsFunc", "FieldsFunc", "FieldsFuncSeq", "IndexFunc",
		"LastIndexFunc", "Map", "TrimFunc", "TrimLeftFunc", "TrimRightFunc"},
}

// exportedOf collects the names a source-interpreted package exports.
func exportedOf(ix *index.Index) []string {
	var out []string
	for name := range ix.Funcs {
		if ast.IsExported(name) {
			out = append(out, name)
		}
	}
	for name := range ix.Vars {
		if ast.IsExported(name) {
			out = append(out, name)
		}
	}
	for name := range ix.Consts {
		if ast.IsExported(name) {
			out = append(out, name)
		}
	}
	for name := range ix.Types {
		if ast.IsExported(name) {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// toolchainMatchesFloor reports whether the Go running the test is the
// module's go directive: the generated tables are produced under that
// floor toolchain, so a newer GOROOT's index sees members the tables
// legitimately cannot bind (they would not compile under the floor).
func toolchainMatchesFloor(t *testing.T) bool {
	t.Helper()
	b, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatalf("go.mod: %v", err)
	}
	var floor string
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) == 2 && f[0] == "go" {
			floor = f[1]
		}
	}
	if floor == "" {
		t.Fatalf("go.mod: no go directive")
	}
	if len(strings.Split(floor, ".")) > 2 {
		floor = strings.Join(strings.Split(floor, ".")[:2], ".")
	}
	v := strings.TrimPrefix(goruntime.Version(), "go")
	v = strings.Join(strings.Split(v, ".")[:2], ".")
	return v == floor
}

// TestGeneratedBindCoversSourceExports checks the bound table exposes
// every member the source-interpreted package exports — the generated
// half plus whatever custom adapters stay handwritten. Members a newer
// test toolchain adds past go.mod's Go floor are reported, not failed
// (CI pins the floor version, so it keeps the strict check).
func TestGeneratedBindCoversSourceExports(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	strict := toolchainMatchesFloor(t)
	for _, path := range genbindPackages {
		se := NewEngine(".", WithPackageModes(map[string]PackageMode{path: ModeSource}))
		sp, err := se.Package(ctx, path)
		if err != nil {
			t.Fatalf("%s: source load: %v", path, err)
		}
		want := exportedOf(runtime.ConcreteIndex(sp.Index))

		be := NewEngine(".")
		names, ok := be.BoundSymbols(path)
		if !ok {
			t.Fatalf("%s: not bound", path)
		}
		have := map[string]bool{}
		for _, n := range names {
			have[n] = true
		}
		for _, n := range genbindSkips[path] {
			have[n] = true
		}
		var missing []string
		for _, n := range want {
			if !have[n] {
				missing = append(missing, n)
			}
		}
		if len(missing) > 0 {
			if strict {
				t.Errorf("%s: bound table misses source-exported members: %v", path, missing)
			} else {
				t.Logf("%s: %d member(s) unseen by the go.mod floor toolchain, unbound: %v", path, len(missing), missing)
			}
		}
	}
}
