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
