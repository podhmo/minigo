package testrun_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo/internal/testrun"
)

func TestChangedSince(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	const testFile = "package %s\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) {}\n"
	dir := writeModule(t, map[string]string{
		"a/a.go":      "package a\n",
		"b/b.go":      "package b\n\nimport _ \"m/a\"\n",
		"b/b_test.go": strings.ReplaceAll(testFile, "%s", "b"),
		"c/c_test.go": strings.ReplaceAll(testFile, "%s", "c"),
	})
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(name, src string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	check := func(pattern, rev, want string) {
		t.Helper()
		got, err := run(t, filepath.Join(dir, pattern), func(o *testrun.Options) { o.ChangedSince = rev })
		if err != nil {
			t.Errorf("Run: %v\n%s", err, got)
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("%s since %s: output mismatch (-want +got):\n%s", pattern, rev, diff)
		}
	}
	git("init", "-q", "-b", "main")
	git("add", ".")
	git("commit", "-qm", "base")
	check("...", "HEAD", "minigo test: 0 of 3 packages affected since HEAD\n")

	const aAndB = "?   \tm/a\t[no test files]\nok  \tm/b\t0.00s\n"
	write("a/a.go", "package a\n\nvar X int\n")
	check("...", "HEAD", "minigo test: 2 of 3 packages affected since HEAD\n"+aAndB)
	check("c", "HEAD", "minigo test: 0 of 1 packages affected since HEAD\n")

	git("checkout", "-qb", "topic")
	git("commit", "-qam", "change a")
	write("c/new.go", "package c\n") // untracked
	check("...", "HEAD", "minigo test: 1 of 3 packages affected since HEAD\nok  \tm/c\t0.00s\n")
	check("...", "main", "minigo test: 3 of 3 packages affected since main\n"+aAndB+"ok  \tm/c\t0.00s\n")

	// a module of its own leaves the import of its former path behind
	git("add", ".")
	git("commit", "-qm", "add c")
	write("a/go.mod", "module other\n")
	got, err := run(t, dir+"/...", func(o *testrun.Options) { o.ChangedSince = "HEAD" })
	if err == nil || !strings.HasPrefix(got, "minigo test: 1 of 2 packages affected since HEAD\n") || !strings.Contains(got, "FAIL\tm/b") {
		t.Errorf("module split: err = %v, output:\n%s", err, got)
	}

	for _, rev := range []string{"nosuch", "--all"} {
		got, err := run(t, dir+"/...", func(o *testrun.Options) { o.ChangedSince = rev })
		if err == nil || !strings.Contains(err.Error(), "not a commit") || got != "" {
			t.Errorf("since %s: err = %v, output %q", rev, err, got)
		}
	}
}
