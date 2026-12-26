package affected

import (
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestSelect(t *testing.T) {
	files := map[string]string{
		"go.mod":                "module example.com/m\n",
		"go.sum":                "",
		"root.go":               "package m\n",
		"a/a.go":                "package a\n",
		"a/a_amd64.s":           "",
		"a/testdata/in.go":      "package in\n",
		"a/testdata/mod/go.mod": "module fixture\n",
		"b/b.go":                "package b\n\nimport \"example.com/m/a\"\n",
		"c/c_test.go":           "package c_test\n\nimport \"example.com/m/b\"\n",
		"emb/e.go":              "package emb\n\nimport _ \"embed\"\n",
		"emb/tmpl/x.html":       "",
		"embuser/u.go":          "package embuser\n\nimport \"example.com/m/emb\"\n",
		"docs/guide.md":         "",
		"sub/go.mod":            "module example.com/sub\n",
		"sub/s.go":              "package sub\n",
		"sub/README.md":         "",
		"subuser/u.go":          "package subuser\n\nimport \"example.com/sub\"\n",
		"nopkg/go.mod":          "module example.com/nopkg\n",
		"nopkg/README.md":       "",
	}
	all := []string{".", "a", "b", "c", "emb", "embuser", "sub", "subuser"}
	for _, tt := range []struct {
		name    string
		changed string
		remove  string
		want    []string
	}{
		{"source", "a/a.go", "", []string{"a", "b", "c"}},
		{"test file", "c/c_test.go", "", []string{"c"}},
		{"assembly", "a/a_amd64.s", "", []string{"a", "b", "c"}},
		{"testdata", "a/testdata/in.go", "", []string{"a"}},
		{"go.mod in testdata", "a/testdata/mod/go.mod", "", []string{"a"}},
		{"embedded file", "emb/tmpl/x.html", "", []string{"emb", "embuser"}},
		{"document", "docs/guide.md", "", []string{"."}},
		{"document of a module", "sub/README.md", "", []string{"sub"}},
		{"module without a package", "nopkg/README.md", "", nil},
		{"go.mod", "go.mod", "", []string{".", "a", "b", "c", "emb", "embuser", "subuser"}},
		{"go.mod of a nested module", "sub/go.mod", "", []string{"sub", "subuser"}},
		{"go.sum", "go.sum", "", nil},
		{"go.work", "go.work", "", all},
		{"deleted file", "a/old.go", "", []string{"a", "b", "c"}},
		{"deleted package", "b/b.go", "b", []string{"c"}},
		{"deleted package nobody imports", "gone/g.go", "", nil},
		{"deleted go.mod", "sub/go.mod", "sub/go.mod", []string{"sub"}},
		{"submodule", "a", "", []string{"a", "b", "c"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			writeTree(t, root, files)
			if tt.remove != "" {
				if err := os.RemoveAll(filepath.Join(root, tt.remove)); err != nil {
					t.Fatal(err)
				}
			}
			s, err := Select(root, []string{tt.changed})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for dir := range s.graph.byDir {
				if !s.Skip(dir) {
					rel, _ := filepath.Rel(root, dir)
					got = append(got, filepath.ToSlash(rel))
				}
			}
			sort.Strings(got)
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("affected mismatch (-want +got):\n%s", diff)
			}
			if s.Skip(filepath.Join(root, "a", "testdata")) {
				t.Error("Skip is true for a directory that was not read")
			}
		})
	}
}
