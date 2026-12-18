package minigo

// P2-13: the generated bind halves agree with source interpretation.

import (
	"context"
	"fmt"
	"go/ast"
	"net/netip"
	"os"
	"regexp"
	goruntime "runtime"
	"sort"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
)

// genbindPackages lists every package with a generated bind half (the
// specs in internal/cmd/genbind/table.go, in the same order).
var genbindPackages = []string{
	"encoding/hex",
	"encoding/base64",
	"crypto/sha256",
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

// hexPtr normalizes pointer-shaped hex literals so rendered host values
// compare equal across engines.
var hexPtr = regexp.MustCompile(`0x[0-9a-f]+`)

// norm renders a script value through its host view — the two engines
// hold results in different internal shapes for the same value.
func norm(v runtime.Value) string {
	if t, ok := v.(*runtime.Tuple); ok {
		out := make([]any, len(t.Elems))
		for i, e := range t.Elems {
			out[i] = hostbridge.GoNative(e)
		}
		return fmt.Sprint(out)
	}
	return hexPtr.ReplaceAllString(fmt.Sprint(hostbridge.GoNative(v)), "0xPTR")
}

// TestGeneratedBindCallParity runs the same call against the bound and
// the source-interpreted package and compares rendered results.
func TestGeneratedBindCallParity(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	calls := []struct {
		path, name string
		args       []any
		wantErr    bool // the call is expected to fail on BOTH engines
	}{
		{"encoding/hex", "EncodeToString", []any{[]byte{0xde, 0xad}}, false},
		{"encoding/hex", "DecodeString", []any{"dead"}, false},
		{"html", "EscapeString", []any{"<a>"}, false},
		{"path", "Join", []any{"a", "b"}, false},
		{"strconv", "Itoa", []any{int64(-42)}, false},
		{"strconv", "Quote", []any{"a\nb"}, false},
		{"unicode/utf8", "RuneCountInString", []any{"héllo"}, false},
		{"unicode/utf8", "ValidString", []any{"ok"}, false},
		{"path/filepath", "Base", []any{"a/b/c"}, false},
		{"unicode", "IsDigit", []any{int64('5')}, false},
		{"unicode", "ToUpper", []any{int64('a')}, false},
		{"bytes", "Contains", []any{[]byte("haystack"), []byte("stack")}, false},
		{"crypto/sha256", "Sum256", []any{[]byte("x")}, false},
		// expected-error entries: both engines must reject — an
		// error on either side of a success case fails instead.
		{"encoding/base64", "NewEncoding", []any{"++"}, true},
		{"context", "WithValue", []any{nil, "k", int64(1)}, true},
		// netip is absent: its source init runs unique.Make through
		// unsafe.Pointer and traps — tracked in TODO.md. context's
		// own values are opaque handles whose bound/source shapes
		// differ by construction, and base64.NewEncoding's *Encoding
		// renders differently — so only their error paths compare.
	}
	for _, c := range calls {
		be := NewEngine(".")
		bp, err := be.Package(ctx, c.path)
		if err != nil {
			t.Fatalf("%s: bound load: %v", c.path, err)
		}
		se := NewEngine(".", WithPackageModes(map[string]PackageMode{c.path: ModeSource}))
		sp, err := se.Package(ctx, c.path)
		if err != nil {
			t.Fatalf("%s: source load: %v", c.path, err)
		}
		bg, berr := be.Call(ctx, bp, c.name, c.args...)
		sg, serr := se.Call(ctx, sp, c.name, c.args...)
		if (berr == nil) != (serr == nil) {
			t.Errorf("%s.%s: bound err %v, source err %v", c.path, c.name, berr, serr)
			continue
		}
		if berr != nil {
			if !c.wantErr {
				t.Errorf("%s.%s: expected success, both engines erred (%v)", c.path, c.name, berr)
			} else {
				t.Logf("%s.%s: both engines erred (%v)", c.path, c.name, berr)
			}
			continue
		}
		if diff := cmp.Diff(norm(sg), norm(bg)); diff != "" {
			t.Errorf("%s.%s parity mismatch (-source +bound):\n%s", c.path, c.name, diff)
		}
	}
}

// TestGeneratedBindExtras checks bound calls the parity loop cannot
// express: nested collection arguments, an array-typed parameter and a
// dst-writeback function.
func TestGeneratedBindExtras(t *testing.T) {
	ctx := context.Background()

	// [][]byte argument: bytes.Join converts element-wise.
	xe := NewEngine(".")
	xp, err := xe.Package(ctx, "bytes")
	if err != nil {
		t.Fatalf("bytes bound load: %v", err)
	}
	j, err := xe.Call(ctx, xp, "Join", []any{[]any{int64('a'), int64('b')}, []any{int64('c')}}, []byte("-"))
	if err != nil {
		t.Fatalf("Join: %v", err)
	}
	if diff := cmp.Diff([]byte("ab-c"), byteSlice(j)); diff != "" {
		t.Errorf("Join (-want +got):\n%s", diff)
	}

	// [4]byte argument: netip.AddrFrom4 converts element-wise.
	be := NewEngine(".")
	bp, err := be.Package(ctx, "net/netip")
	if err != nil {
		t.Fatalf("netip bound load: %v", err)
	}
	v, err := be.Call(ctx, bp, "AddrFrom4", []any{int64(127), int64(0), int64(0), int64(1)})
	if err != nil {
		t.Fatalf("AddrFrom4: %v", err)
	}
	got, _ := hostbridge.GoNative(v).(netip.Addr)
	if diff := cmp.Diff("127.0.0.1", got.String()); diff != "" {
		t.Errorf("AddrFrom4 (-want +got):\n%s", diff)
	}

	// dst-writeback: hex.Encode writes into the script slice's elements.
	hp, err := be.Package(ctx, "encoding/hex")
	if err != nil {
		t.Fatalf("hex bound load: %v", err)
	}
	dst := &runtime.Slice{Elems: []runtime.Value{
		runtime.ByteValue(0), runtime.ByteValue(0),
		runtime.ByteValue(0), runtime.ByteValue(0)}}
	n, err := be.Call(ctx, hp, "Encode", dst, []any{int64(0xde), int64(0xad)})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if diff := cmp.Diff(int64(4), hostbridge.GoNative(n)); diff != "" {
		t.Errorf("Encode n (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]byte("dead"), byteSlice(dst)); diff != "" {
		t.Errorf("dst not written back (-want +got):\n%s", diff)
	}

	// a named []byte dst unwraps to its inner slice for writeback.
	named := &runtime.Named{V: &runtime.Slice{Elems: []runtime.Value{
		runtime.ByteValue(0), runtime.ByteValue(0)}}}
	if _, err := be.Call(ctx, hp, "Encode", named, []any{int64('a')}); err != nil {
		t.Fatalf("Encode into a named []byte: %v", err)
	}
	if diff := cmp.Diff([]byte("61"), byteSlice(named.V.(*runtime.Slice))); diff != "" {
		t.Errorf("named dst not written back (-want +got):\n%s", diff)
	}

	// a malformed src decodes a prefix only: n counts it, the buffer
	// keeps its tail, and the error arrives as a script value.
	ddst := &runtime.Slice{Elems: []runtime.Value{
		runtime.ByteValue(0), runtime.ByteValue(0), runtime.ByteValue(0xff)}}
	d, err := be.Call(ctx, hp, "Decode", ddst, []any{int64('6'), int64('1'), int64('z'), int64('z')})
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	tup, ok := d.(*runtime.Tuple)
	if !ok || len(tup.Elems) != 2 {
		t.Fatalf("Decode result = %T, want (n, err) tuple", d)
	}
	if diff := cmp.Diff(int64(1), hostbridge.GoNative(tup.Elems[0])); diff != "" {
		t.Errorf("Decode n (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]byte{'a', 0, 0xff}, byteSlice(ddst)); diff != "" {
		t.Errorf("partial decode wrote past n (-want +got):\n%s", diff)
	}
}
