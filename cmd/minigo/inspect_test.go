package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/internal/navigate"
)

func TestWriteInspect(t *testing.T) {
	d := &navigate.Decl{Symbol: "a/b.F", Kind: "func", Signature: "func F()", File: "b/f.go", Line: 4, Column: 6, EndLine: 5, SourceLine: 3, Source: "// F is.\nfunc F() {\n}"}
	total := 2
	out := &inspectOutput{Results: []any{d}, Total: &total, Notes: []string{"n"}, Errors: []string{"e"}}
	for _, tc := range []struct{ cmd, want string }{
		{"symbols", "b/f.go:4:6: a/b.F  func F()\n"},
		{"def", "b/f.go:3-5: a/b.F\n// F is.\nfunc F() {\n}\n"},
		{"doc", "b/f.go:4:6: a/b.F\nfunc F()\n"},
	} {
		var stdout, stderr bytes.Buffer
		if err := writeInspect(&stdout, &stderr, tc.cmd, out, false); !errors.Is(err, errInspect) {
			t.Errorf("%s: err = %v, want errInspect", tc.cmd, err)
		}
		if diff := cmp.Diff(tc.want, stdout.String()); diff != "" {
			t.Errorf("%s stdout mismatch (-want +got):\n%s", tc.cmd, diff)
		}
		if diff := cmp.Diff("note: n\nminigo inspect: e\n", stderr.String()); diff != "" {
			t.Errorf("%s stderr mismatch (-want +got):\n%s", tc.cmd, diff)
		}
	}

	// --json keeps everything on stdout, and an empty result is a list.
	var stdout, stderr bytes.Buffer
	if err := writeInspect(&stdout, &stderr, "def", &inspectOutput{Errors: []string{"e"}}, true); !errors.Is(err, errInspect) {
		t.Errorf("json: err = %v, want errInspect", err)
	}
	var got map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(map[string]any{"results": []any{}, "errors": []any{"e"}}, got); diff != "" {
		t.Errorf("json mismatch (-want +got):\n%s", diff)
	}
	if stderr.Len() > 0 {
		t.Errorf("json wrote to stderr: %s", stderr.String())
	}
}

func TestWriteInspectSearches(t *testing.T) {
	d := &navigate.Decl{Symbol: "a/b.T", Signature: "type T struct", File: "b/f.go", Line: 4, Column: 6}
	refs := &navigate.Refs{
		Symbol: "a/b.T.M", Total: 1, ViaTotal: 1,
		Refs:      []*navigate.Ref{{File: "x.go", Line: 1, Column: 2, In: "a/x.F", Text: "t.M()"}},
		Via:       []*navigate.Ref{{File: "x.go", Line: 3, Column: 4, Text: "i.M()", Interface: "a/x.I"}},
		Undecided: []*navigate.Ref{{File: "x.go", Line: 5, Column: 6, Text: "u.M()", Reason: "why"}},
		Alike:     []*navigate.Decl{{Symbol: "a/b.U.M", File: "b/f.go", Line: 7, Column: 8}},
	}
	impls := &navigate.Impls{
		Symbol: "a/x.I", Total: 1,
		Types:     []*navigate.Impl{{Decl: d, Pointer: true}},
		Undecided: []*navigate.Impl{{Decl: d, Reason: "why"}},
	}
	var stdout, stderr bytes.Buffer
	if err := writeInspect(&stdout, &stderr, "refs", &inspectOutput{Results: []any{refs, impls}}, false); err != nil {
		t.Fatal(err)
	}
	want := `a/b.T.M: 1 reference(s)
x.go:1:2: t.M()  [in x.F]
through an interface: 1 call(s) that may reach it
x.go:3:4: i.M()
    a/x.I
undecided: 1 place(s) use the name in a way that could not be resolved
x.go:5:6: u.M()
    why
not (fully) covered above: 1 other method(s) with this name and signature; run refs on those your change affects
b/f.go:7:8: a/b.U.M

a/x.I: 1 implementation(s)
b/f.go:4:6: *a/b.T  type T struct
undecided: 1 type(s) may implement it
b/f.go:4:6: a/b.T  type T struct
    why
`
	if diff := cmp.Diff(want, stdout.String()); diff != "" {
		t.Errorf("stdout mismatch (-want +got):\n%s", diff)
	}
}

func TestJoined(t *testing.T) {
	pkg := &navigate.PackageError{Ref: "./store"}
	for _, tc := range []struct {
		args []string
		err  error
		want string
	}{
		{[]string{"./store", "Store.Get"}, pkg, ", such as ./store.Store.Get"},
		{[]string{"./store"}, pkg, ""},
		{[]string{"./store", "./web.New"}, pkg, ""},
		{[]string{"./store", "Store.Get"}, errors.New("other"), ""},
	} {
		if diff := cmp.Diff(tc.want, joined(tc.args, tc.err)); diff != "" {
			t.Errorf("joined(%q, %v) mismatch (-want +got):\n%s", tc.args, tc.err, diff)
		}
	}
}
