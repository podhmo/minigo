package integrationtest

// Blackbox parity checks for generated binds. The source-export coverage
// matrix stays in the root package because it reads concrete indexes.

import (
	"context"
	"fmt"
	"net/netip"
	"regexp"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/runtime"
)

// hexPtr normalizes pointer-shaped hex literals so rendered host values
// compare equal across engines.
var hexPtr = regexp.MustCompile(`0x[0-9a-f]+`)

// norm renders a script value through its host view — the two engines
// hold results in different internal shapes for the same value.
func norm(v runtime.Value) string {
	if t, ok := v.(*runtime.Tuple); ok {
		out := make([]any, len(t.Elems))
		for i, e := range t.Elems {
			out[i] = runtime.DeepUnwrap(e)
		}
		return fmt.Sprint(out)
	}
	return hexPtr.ReplaceAllString(fmt.Sprint(runtime.DeepUnwrap(v)), "0xPTR")
}

// byteSliceValue renders a script byte slice through the public value
// surface. DeepUnwrap represents script slices as []any with numeric
// elements; bound host byte slices may already be []byte.
func byteSliceValue(v runtime.Value) []byte {
	switch x := runtime.DeepUnwrap(v).(type) {
	case []byte:
		return x
	case []any:
		out := make([]byte, len(x))
		for i, e := range x {
			switch n := e.(type) {
			case byte:
				out[i] = n
			case int64:
				out[i] = byte(n)
			}
		}
		return out
	default:
		return nil
	}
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
		be := minigo.NewEngine(".")
		bp, err := be.Package(ctx, c.path)
		if err != nil {
			t.Fatalf("%s: bound load: %v", c.path, err)
		}
		se := minigo.NewEngine(".", minigo.WithPackageModes(map[string]minigo.PackageMode{c.path: minigo.ModeSource}))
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
	xe := minigo.NewEngine(".")
	xp, err := xe.Package(ctx, "bytes")
	if err != nil {
		t.Fatalf("bytes bound load: %v", err)
	}
	j, err := xe.Call(ctx, xp, "Join", []any{[]any{int64('a'), int64('b')}, []any{int64('c')}}, []byte("-"))
	if err != nil {
		t.Fatalf("Join: %v", err)
	}
	if diff := cmp.Diff([]byte("ab-c"), byteSliceValue(j)); diff != "" {
		t.Errorf("Join (-want +got):\n%s", diff)
	}

	// [4]byte argument: netip.AddrFrom4 converts element-wise.
	be := minigo.NewEngine(".")
	bp, err := be.Package(ctx, "net/netip")
	if err != nil {
		t.Fatalf("netip bound load: %v", err)
	}
	v, err := be.Call(ctx, bp, "AddrFrom4", []any{int64(127), int64(0), int64(0), int64(1)})
	if err != nil {
		t.Fatalf("AddrFrom4: %v", err)
	}
	got, _ := runtime.DeepUnwrap(v).(netip.Addr)
	if diff := cmp.Diff("127.0.0.1", got.String()); diff != "" {
		t.Errorf("AddrFrom4 (-want +got):\n%s", diff)
	}

	// dst-writeback: hex.Encode writes into the script slice's elements.
	hp, err := be.Package(ctx, "encoding/hex")
	if err != nil {
		t.Fatalf("hex bound load: %v", err)
	}
	dst := runtime.NewSlice([]runtime.Value{
		runtime.ByteValue(0), runtime.ByteValue(0),
		runtime.ByteValue(0), runtime.ByteValue(0)}, nil)
	n, err := be.Call(ctx, hp, "Encode", dst, []any{int64(0xde), int64(0xad)})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if diff := cmp.Diff(int64(4), runtime.DeepUnwrap(n)); diff != "" {
		t.Errorf("Encode n (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]byte("dead"), byteSliceValue(dst)); diff != "" {
		t.Errorf("dst not written back (-want +got):\n%s", diff)
	}

	// a named []byte dst unwraps to its inner slice for writeback.
	named := &runtime.Named{V: runtime.NewSlice([]runtime.Value{
		runtime.ByteValue(0), runtime.ByteValue(0)}, nil)}
	if _, err := be.Call(ctx, hp, "Encode", named, []any{int64('a')}); err != nil {
		t.Fatalf("Encode into a named []byte: %v", err)
	}
	if diff := cmp.Diff([]byte("61"), byteSliceValue(named.V.(*runtime.Slice))); diff != "" {
		t.Errorf("named dst not written back (-want +got):\n%s", diff)
	}

	// a malformed src decodes a prefix only: n counts it, the buffer
	// keeps its tail, and the error arrives as a script value.
	ddst := runtime.NewSlice([]runtime.Value{
		runtime.ByteValue(0), runtime.ByteValue(0), runtime.ByteValue(0xff)}, nil)
	d, err := be.Call(ctx, hp, "Decode", ddst, []any{int64('6'), int64('1'), int64('z'), int64('z')})
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	tup, ok := d.(*runtime.Tuple)
	if !ok || len(tup.Elems) != 2 {
		t.Fatalf("Decode result = %T, want (n, err) tuple", d)
	}
	if diff := cmp.Diff(int64(1), runtime.DeepUnwrap(tup.Elems[0])); diff != "" {
		t.Errorf("Decode n (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]byte{'a', 0, 0xff}, byteSliceValue(ddst)); diff != "" {
		t.Errorf("partial decode wrote past n (-want +got):\n%s", diff)
	}
}
