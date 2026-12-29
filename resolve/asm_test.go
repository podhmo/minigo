package resolve_test

import (
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/podhmo/minigo/resolve"
)

// TestReadPackageFilesAssembly: the interpreter cannot run assembly, so a
// package that has some answers with its files for a build without it, under
// whichever of the tags purego, noasm and appengine it knows.
func TestReadPackageFilesAssembly(t *testing.T) {
	for _, tag := range []string{"purego", "noasm", "appengine"} {
		t.Run(tag, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, dir, "p.go", "package p\n")
			writeFile(t, dir, "asm.go", "//go:build !"+tag+"\n\npackage p\n\nfunc add(a, b int) int\n")
			writeFile(t, dir, "asm_"+runtime.GOARCH+".s", "//go:build !"+tag+"\n\nTEXT ·add(SB), $0\n")
			writeFile(t, dir, "generic.go", "//go:build "+tag+"\n\npackage p\n\nfunc add(a, b int) int { return a + b }\n")
			meta, err := resolve.ReadPackageFiles(dir, "example.com/p", resolve.BuildConfig{})
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, f := range meta.GoFiles {
				names = append(names, filepath.Base(f))
			}
			slices.Sort(names)
			if want := []string{"generic.go", "p.go"}; !slices.Equal(names, want) {
				t.Errorf("files = %v, want %v", names, want)
			}
		})
	}
	t.Run("without assembly", func(t *testing.T) {
		// the tags say more than "no assembly" to some packages: one that has
		// none keeps its files
		dir := t.TempDir()
		writeFile(t, dir, "p.go", "//go:build !appengine\n\npackage p\n")
		meta, err := resolve.ReadPackageFiles(dir, "example.com/p", resolve.BuildConfig{})
		if err != nil {
			t.Fatal(err)
		}
		if len(meta.GoFiles) != 1 {
			t.Errorf("files = %v, want p.go alone", meta.GoFiles)
		}
	})
}
