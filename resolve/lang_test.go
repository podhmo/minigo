package resolve

import (
	"os"
	"path/filepath"
	"testing"
)

func TestModuleLang(t *testing.T) {
	root := t.TempDir()
	for name, data := range map[string]string{
		"app/go.mod":               "module app\n\ngo 1.24\n",
		"app/sub/x.go":             "package sub\n",
		"app/vendor/modules.txt":   "# a.com/new v1.0.0\n## explicit; go 1.22\na.com/new\n# a.com/old v1.0.0\n## explicit\na.com/old/p\n",
		"app/vendor/a.com/new/x":   "",
		"app/vendor/a.com/old/p/x": "",
		"mod/a.com/x@v1.0.0/p/x":   "",
		"nogo/go.mod":              "module nogo\n",
		"broken/go.mod":            "modul\n",
	} {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for dir, want := range map[string]string{
		"app":                    "1.24",
		"app/sub":                "1.24",
		"app/vendor/a.com/new":   "1.22",
		"app/vendor/a.com/old/p": "1.16",
		"mod/a.com/x@v1.0.0/p":   "1.16",
		"nogo":                   "1.16",
		"broken":                 "",
	} {
		if got := ModuleLang(filepath.Join(root, filepath.FromSlash(dir))); got != want {
			t.Errorf("ModuleLang(%s) = %q, want %q", dir, got, want)
		}
	}
}
