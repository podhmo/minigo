package locator

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestIndirectRequirements covers a go.mod that predates go 1.17 and names
// its direct dependencies only.
func TestIndirectRequirements(t *testing.T) {
	cache := t.TempDir()
	for file, content := range map[string]string{
		"cache/download/example.com/a/@v/v1.0.0.mod":      "module example.com/a\nrequire (\n\texample.com/c v1.1.0\n)\n",
		"cache/download/example.com/b/@v/v1.0.0.mod":      "module example.com/b\nrequire example.com/c v1.3.0\n",
		"cache/download/example.com/c/@v/v1.1.0.mod":      "module example.com/c\nrequire example.com/f v0.2.0\n",
		"cache/download/example.com/c/@v/v1.3.0.mod":      "module example.com/c\nrequire (\n\texample.com/d v0.5.0\n\texample.com/a v0.9.0\n)\n",
		"cache/download/example.com/d-fork/@v/v0.6.0.mod": "module example.com/d\nrequire example.com/e v0.0.1\n",
	} {
		path := filepath.Join(cache, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const requires = `
require (
	example.com/a v1.0.0
	example.com/b v1.0.0
)
replace example.com/d => example.com/d-fork v0.6.0
`
	direct := map[string]string{"example.com/a": "v1.0.0", "example.com/b": "v1.0.0"}
	for name, tt := range map[string]struct {
		version string
		want    map[string]string
	}{
		"before 1.17": {"go 1.16\n", map[string]string{
			"example.com/a": "v1.0.0", "example.com/b": "v1.0.0", "example.com/c": "v1.3.0",
			"example.com/d": "v0.5.0", "example.com/e": "v0.0.1", "example.com/f": "v0.2.0",
		}},
		"no go line": {"", map[string]string{
			"example.com/a": "v1.0.0", "example.com/b": "v1.0.0", "example.com/c": "v1.3.0",
			"example.com/d": "v0.5.0", "example.com/e": "v0.0.1", "example.com/f": "v0.2.0",
		}},
		// only a version that is not selected requires what is excluded
		"exclude": {"exclude (\n\texample.com/f v0.2.0\n\texample.com/d v0.5.0\n)\n", map[string]string{
			"example.com/a": "v1.0.0", "example.com/b": "v1.0.0", "example.com/c": "v1.3.0",
		}},
		"1.17": {"go 1.17\n", direct},
	} {
		t.Run(name, func(t *testing.T) {
			content := []byte("module example.com/m\n" + tt.version + requires)
			l := &Locator{modulePath: "example.com/m", goModCache: cache}
			var err error
			if l.requires, err = getRequireDirectivesFromBytes(content); err != nil {
				t.Fatal(err)
			}
			if l.replaces, err = getReplaceDirectivesFromBytes(content); err != nil {
				t.Fatal(err)
			}
			if !listsAllModules(content) {
				l.addIndirect(content)
			}
			if diff := cmp.Diff(tt.want, l.requires); diff != "" {
				t.Errorf("requires mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
