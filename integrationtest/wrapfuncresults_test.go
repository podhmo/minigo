package integrationtest

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/runtime"
)

// TestWrapFuncResultsValues pins what a script and the host see of the
// results of a WrapFuncResults binding. Reading errors is covered by the
// external-module test of gen-intrinsics.
func TestWrapFuncResultsValues(t *testing.T) {
	items := []string{"a", "b"}
	wrap := minigo.WrapFuncResults
	symbols := map[string]runtime.Value{
		"Max":  wrap("h.Max", func() uint64 { return 1<<64 - 1 }),
		"JSON": wrap("h.JSON", func(v any) string { b, _ := json.Marshal(v); return string(b) }),
		"Items": wrap("h.Items", func() []string {
			return items
		}),
		"First": wrap("h.First", func() string { return items[0] }),
		"SelfMap": wrap("h.SelfMap", func() map[any]any {
			m := map[any]any{}
			m["self"] = m
			return m
		}),
		"SelfSlice": wrap("h.SelfSlice", func() []any {
			s := make([]any, 1)
			s[0] = s
			return s
		}),
		"Mixed":  wrap("h.Mixed", func() []any { return []any{1, "x"} }),
		"NilAny": wrap("h.NilAny", func() []any { return nil }),
		"NilMap": wrap("h.NilMap", func() map[any]any { return nil }),
	}
	for name, tc := range map[string]struct{ body, want string }{
		"uint64 beyond int64 stays unsigned": {
			`x := h.Max(); fmt.Printf("%T ", x); fmt.Println(x, h.JSON(x))`,
			"uint64 18446744073709551615 18446744073709551615\n",
		},
		"a write to a slice reaches the host": {
			`xs := h.Items(); xs[0] = "new"; fmt.Println(xs, h.First())`,
			"[new b] new\n",
		},
		"a container that holds itself": {
			`fmt.Println(len(h.SelfMap()), len(h.SelfSlice()))`,
			"1 1\n",
		},
		"[]any": {
			`xs := h.Mixed(); xs = append(xs, 7); n, ok := xs[0].(int); fmt.Println(xs, xs[1:], n, ok)`,
			"[1 x 7] [x 7] 1 true\n",
		},
		"nil containers": {
			`xs, m := h.NilAny(), h.NilMap(); fmt.Println(xs == nil, m == nil, len(append(xs, 1)))`,
			"true true 1\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for file, src := range map[string]string{
				"go.mod":  "module example.com/m\n\ngo 1.24\n",
				"main.go": "package main\n\nimport (\n\t\"fmt\"\n\n\t\"example.com/h\"\n)\n\nfunc main() { " + tc.body + " }\n",
			} {
				if err := os.WriteFile(filepath.Join(dir, file), []byte(src), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			var out bytes.Buffer
			e := minigo.NewEngine(dir, minigo.WithOutput(&out), testAssets)
			e.Bind("example.com/h", symbols)
			if _, err := e.Run(context.Background(), dir, "main"); err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tc.want, out.String()); diff != "" {
				t.Errorf("output mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
