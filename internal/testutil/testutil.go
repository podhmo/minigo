// Package testutil holds fixtures shared by tests across package boundaries.
package testutil

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// WriteMultiFilePackage writes a package of nFiles .go files, each holding
// nFuncs small functions plus a type and a var, so the parse+index+init
// pipeline sees a realistic amount of syntax per load.
func WriteMultiFilePackage(tb testing.TB, dir string, nFiles, nFuncs int) {
	tb.Helper()
	for f := range nFiles {
		w := []byte("package forkpkg\n\n")
		w = fmt.Appendf(w, "type T%d struct { A int; B string }\n", f)
		w = fmt.Appendf(w, "var G%d = %d\n\n", f, f)
		for i := range nFuncs {
			w = fmt.Appendf(w, `func F%d_%d(x int) int {
	y := x + %d
	if y > 100 {
		y = y - 100
	}
	m := map[string]int{"a": y, "b": x}
	s := 0
	for _, v := range m {
		s += v
	}
	return s + y
}

`, f, i, i)
		}
		name := filepath.Join(dir, fmt.Sprintf("file%02d.go", f))
		if err := os.WriteFile(name, w, 0o644); err != nil {
			tb.Fatal(err)
		}
	}
	// an entry point for Call
	main := "package forkpkg\n\nfunc main() {}\nfunc Entry() int { return F0_0(1) }\n"
	if err := os.WriteFile(filepath.Join(dir, "entry.go"), []byte(main), 0o644); err != nil {
		tb.Fatal(err)
	}
}
