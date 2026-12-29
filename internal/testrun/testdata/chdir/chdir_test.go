package chdir

import (
	"os"
	"path/filepath"
	"testing"
)

func TestChdir(t *testing.T) {
	before, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	pwd := os.Getenv("PWD")
	t.Run("sub", func(t *testing.T) {
		t.Chdir("sub")
		if _, err := os.ReadFile("f.txt"); err != nil {
			t.Error(err)
		}
		want := filepath.Join(before, "sub")
		if wd, _ := os.Getwd(); wd != want || os.Getenv("PWD") != want {
			t.Errorf("Getwd %q, PWD %q, want %q", wd, os.Getenv("PWD"), want)
		}
		t.Chdir(t.TempDir())
	})
	if wd, _ := os.Getwd(); wd != before || os.Getenv("PWD") != pwd {
		t.Errorf("after: Getwd %q, PWD %q, want %q and %q", wd, os.Getenv("PWD"), before, pwd)
	}
}
