package integrationtest

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/runtime"
)

type hostCallbackSlice []func() int

func invokeHostCallback(fn func() int) (result int, panicked any) {
	defer func() { panicked = recover() }()
	return fn(), nil
}

// TestBuiltinHostCallbackDiesWithProcess pins process expiry for script
// callbacks marshaled into a host slice by append/copy. The host can retain
// the slice after Run returns, so the conversion must capture the process
// caller rather than the reusable bare VM.
func TestBuiltinHostCallbackDiesWithProcess(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{"append", `xs := cbhost.NewAppend(); xs = append(xs, func() int { return 7 }); cbhost.Store(xs)`},
		{"copy", `xs := cbhost.NewCopy(); copy(xs, []func() int{func() int { return 7 }}); cbhost.Store(xs)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for file, src := range map[string]string{
				"go.mod":  "module example.com/m\n\ngo 1.24\n",
				"main.go": "package main\n\nimport \"example.com/cbhost\"\n\nfunc main() { " + tc.body + " }\n",
			} {
				if err := os.WriteFile(filepath.Join(dir, file), []byte(src), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			var stored hostCallbackSlice
			e := minigo.NewEngine(dir, testAssets)
			e.Bind("example.com/cbhost", map[string]runtime.Value{
				"NewAppend": &runtime.GoValue{V: func() hostCallbackSlice { return make(hostCallbackSlice, 0, 1) }},
				"NewCopy":   &runtime.GoValue{V: func() hostCallbackSlice { return make(hostCallbackSlice, 1) }},
				"Store":     &runtime.GoValue{V: func(xs hostCallbackSlice) { stored = xs }},
			})
			if _, err := e.Run(context.Background(), dir, "main"); err != nil {
				t.Fatal(err)
			}
			if len(stored) != 1 || stored[0] == nil {
				t.Fatalf("host did not retain one callback: %#v", stored)
			}
			result, panicked := invokeHostCallback(stored[0])
			if panicked == nil {
				t.Fatalf("expired host callback ran and returned %d", result)
			}
		})
	}
}
