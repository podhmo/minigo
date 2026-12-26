package affected

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestSelect(t *testing.T) {
	files := map[string]string{
		"go.mod":                          "module example.com/m\n",
		"go.sum":                          "",
		"root.go":                         "package m\n",
		"a/a.go":                          "package a\n",
		"a/a_amd64.s":                     "",
		"a/testdata/in.go":                "package in\n",
		"a/testdata/mod/go.mod":           "module fixture\n",
		"b/b.go":                          "package b\n\nimport \"example.com/m/a\"\n",
		"c/c_test.go":                     "package c_test\n\nimport \"example.com/m/b\"\n",
		"emb/e.go":                        "package emb\n\nimport \"embed\"\n\n//go:embed tmpl all:part/page.*\nvar fs embed.FS\n",
		"emb/part/p.go":                   "package part\n",
		"emb/part/page.html":              "",
		"emb/part/note.txt":               "",
		"emb/tmpl/x.html":                 "",
		"embuser/u.go":                    "package embuser\n\nimport \"example.com/m/emb\"\n",
		"docs/guide.md":                   "",
		"sub/go.mod":                      "module example.com/sub\n",
		"sub/s.go":                        "package sub\n",
		"sub/README.md":                   "",
		"subuser/u.go":                    "package subuser\n\nimport \"example.com/sub\"\n",
		"nopkg/go.mod":                    "module example.com/nopkg\n",
		"nopkg/README.md":                 "",
		"fork/go.mod":                     "module example.com/fork\n",
		"fork/x/x.go":                     "package x\n",
		"forkuser/go.mod":                 "module example.com/forkuser\n\nreplace (\n\texample.com/orig v1.0.0 => ../fork // local\n\texample.com/far => example.com/fork v1.0.0\n)\n\nreplace \"example.com/hidden\" => ./testdata/hidden\n",
		"forkuser/u.go":                   "package forkuser\n\nimport \"example.com/orig/x\"\n",
		"forkuser/h/h.go":                 "package h\n\nimport \"example.com/hidden\"\n",
		"forkuser/far/f.go":               "package far\n\nimport \"example.com/far/x\"\n",
		"forkuser/testdata/hidden/go.mod": "module example.com/hidden\n",
		"forkuser/testdata/hidden/h.go":   "package hidden\n",
		"nested/in/i.go":                  "package in\n",
		"nesteduser/u.go":                 "package nesteduser\n\nimport \"example.com/m/nested/in\"\n",
	}
	ofRoot := []string{".", "a", "b", "c", "emb", "emb/part", "embuser", "nested/in", "nesteduser", "subuser"}
	all := append([]string{"fork/x", "forkuser", "forkuser/far", "forkuser/h", "sub"}, ofRoot...)
	sort.Strings(all)
	for _, tt := range []struct {
		name    string
		changed string
		remove  string
		write   string // the new content of changed
		want    []string
	}{
		{"source", "a/a.go", "", "", []string{"a", "b", "c"}},
		{"test file", "c/c_test.go", "", "", []string{"c"}},
		{"assembly", "a/a_amd64.s", "", "", []string{"a", "b", "c"}},
		{"testdata", "a/testdata/in.go", "", "", []string{"a"}},
		{"go.mod in testdata", "a/testdata/mod/go.mod", "", "", []string{"a"}},
		{"embedded file", "emb/tmpl/x.html", "", "", []string{"emb", "embuser"}},
		{"document", "docs/guide.md", "", "", []string{"."}},
		{"document of a module", "sub/README.md", "", "", []string{"sub"}},
		{"module without a package", "nopkg/README.md", "", "", nil},
		{"go.mod", "go.mod", "", "", ofRoot},
		{"go.mod of a nested module", "sub/go.mod", "", "", []string{"sub", "subuser"}},
		{"go.sum", "go.sum", "", "", nil},
		{"go.work", "go.work", "", "", all},
		{"deleted file", "a/old.go", "", "", []string{"a", "b", "c"}},
		{"deleted package", "b/b.go", "b", "", []string{"c"}},
		{"deleted package nobody imports", "gone/g.go", "", "", nil},
		{"deleted go.mod", "sub/go.mod", "sub/go.mod", "", []string{"sub", "subuser"}},
		{"added go.mod", "nested/go.mod", "", "module example.com/nested\n", []string{"nested/in", "nesteduser"}},
		{"renamed module", "sub/go.mod", "", "module example.com/renamed\n", []string{"sub", "subuser"}},
		{"embedded from another package's directory", "emb/part/page.html", "", "", []string{"emb", "emb/part", "embuser"}},
		{"deleted embedded file", "emb/part/page.txt", "", "", []string{"emb", "emb/part", "embuser"}},
		{"not embedded", "emb/part/note.txt", "", "", []string{"emb/part"}},
		{"replacement with another module path", "fork/x/x.go", "", "", []string{"fork/x", "forkuser"}},
		{"replacement in testdata", "forkuser/testdata/hidden/h.go", "", "", []string{"forkuser", "forkuser/h"}},
		{"submodule", "a", "", "", []string{"a", "b", "c"}},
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
			if tt.write != "" {
				writeTree(t, root, map[string]string{tt.changed: tt.write})
			}
			s, err := Select(root, []string{tt.changed}, func(name string) ([]byte, error) {
				src, ok := files[filepath.ToSlash(name)]
				if !ok {
					return nil, fs.ErrNotExist
				}
				return []byte(src), nil
			})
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

func TestSelectWithoutModule(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{"a.go": "package a\n"})
	s, err := Select(root, []string{"a.go"}, func(string) ([]byte, error) { return nil, fs.ErrNotExist })
	if err != nil {
		t.Fatal(err)
	}
	if s.Skip(root) {
		t.Error("Skip is true for a package outside a module")
	}
}
