package integrationtest

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/podhmo/minigo"
)

// TestSliceViewTraps covers views of numbers as bytes that a copy cannot
// stand for: something is stored while the view is in use.
func TestSliceViewTraps(t *testing.T) {
	const view = "unsafe.Slice((*byte)(unsafe.Pointer(&src[0])), 4)"
	tests := []struct {
		name string
		body string
	}{
		{"alias", "alias := src; b := " + view + "; alias[0] = 9; return b[0]"},
		{"own Write", "w{}.Write(" + view + "); return byte(src[0])"},
		{"call", "b := " + view + "; store(); return b[0]"},
		{"later argument", "return first(" + view + ", store())"},
		{"callee", "return firstAfterStore(" + view + ")"},
		{"range body", "n := byte(0); for _, x := range " + view + " { store(); n += x }; return n"},
		{"array variable", "arr := [1]uint32{}; src := arr[:]; b := " + view + "; arr = [1]uint32{9}; return b[0]"},
		{"closure", "b := " + view + "; f := func() byte { return b[0] }; src[0] = 9; return f()"},
		{"returned view", "b := whole(); store(); return b[0]"},
		{"copy", "b := " + view + "; copy(src, []uint32{9}); return b[0]"},
		{"append", "alias := src[:0]; b := " + view + "; _ = append(alias, 9); return b[0]"},
	}
	const decls = `package p

import "unsafe"

var src = []uint32{0}

type w struct{}

func (w) Write(b []byte) (int, error) { b[0] = 1; return 1, nil }

func store() int { src[0] = 9; return 1 }

func first(b []byte, n int) byte { return b[0] }

func firstAfterStore(b []byte) byte { store(); return b[0] }

func whole() []byte { return ` + view + ` }

func Run() byte { `
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeModule(t, dir, map[string]string{
				"go.mod":                   "module example.com/p\n\ngo 1.24\n",
				filepath.Join("p", "p.go"): decls + tt.body + " }\n",
			})
			got, err := minigo.NewEngine(dir).Run(context.Background(), filepath.Join(dir, "p"), "Run")
			if err == nil || !strings.Contains(err.Error(), "is supported only where the code reads it") {
				t.Errorf("Run() = %v, %v, want a trap", got, err)
			}
		})
	}
}

// TestDebugSettingsPerSession: runtime/debug starts from its defaults in
// every session.
func TestDebugSettingsPerSession(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, map[string]string{
		"go.mod": "module example.com/p\n\ngo 1.24\n",
		"p.go":   "package p\n\nimport \"runtime/debug\"\n\nfunc Set(n int) int { return debug.SetGCPercent(n) }\n",
	})
	e := minigo.NewEngine(dir)
	for _, n := range []int64{50, 25} {
		s := e.NewSession()
		for _, want := range []int64{100, n} {
			got, err := s.Run(context.Background(), dir, "Set", n)
			if err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Errorf("Set(%d) = %v, want %d", n, got, want)
			}
		}
	}
}
