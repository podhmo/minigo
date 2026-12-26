package testrun_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/internal/testrun"
)

func TestTree(t *testing.T) {
	const base = "github.com/podhmo/minigo/internal/testrun/testdata/tree"
	const bFails = "--- FAIL: TestB (0.00s)\n    b_test.go:5: boom\nFAIL\nFAIL\t" + base + "/b\t0.00s\n"
	const cNoTests = "?   \t" + base + "/c\t[no test files]\n"

	for _, tt := range []struct {
		name   string
		dir    string
		mutate func(*testrun.Options)
		want   string
		failed bool
	}{
		{
			name:   "quiet",
			dir:    "testdata/tree/...",
			want:   "ok  \t" + base + "/a\t0.00s\n" + bFails + cNoTests + "FAIL\n",
			failed: true,
		},
		{
			name: "verbose",
			dir:  "testdata/tree/a/...",
			mutate: func(o *testrun.Options) {
				o.Verbose = true
			},
			want: "=== RUN   TestCwd\n--- PASS: TestCwd (0.00s)\nPASS\nok  \t" + base + "/a\t0.00s\n",
		},
		{
			name:   "no tests to run",
			dir:    "testdata/tree/...",
			mutate: func(o *testrun.Options) { o.Run = "TestCwd" },
			want:   "ok  \t" + base + "/a\t0.00s\nok  \t" + base + "/b\t0.00s [no tests to run]\n" + cNoTests,
		},
		{
			name:   "failfast",
			dir:    "testdata/tree/...",
			mutate: func(o *testrun.Options) { o.FailFast = true },
			want:   "ok  \t" + base + "/a\t0.00s\n" + bFails + "FAIL\n",
			failed: true,
		},
		{
			name: "nested module as root",
			dir:  "testdata/tree/nested/...",
			want: "ok  \texample.com/nested\t0.00s\n",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := run(t, tt.dir, tt.mutate)
			if tt.failed != errors.Is(err, testrun.ErrFailed) || (!tt.failed && err != nil) {
				t.Errorf("Run err = %v, want failure %v", err, tt.failed)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("output mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// A package whose files cannot be read fails alone; the next one still runs.
func TestTreeSetupFailed(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{
		"go.mod":      "module m\n\ngo 1.27\n",
		"a/a.go":      "//go:build a b\n\npackage a\n",
		"b/b_test.go": "package b\n\nimport \"testing\"\n\nfunc TestB(t *testing.T) {}\n",
	} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := run(t, dir+"/...", nil)
	if !errors.Is(err, testrun.ErrFailed) {
		t.Errorf("Run err = %v, want ErrFailed", err)
	}
	diagnostic, report, _ := strings.Cut(got, "\n")
	if !strings.Contains(diagnostic, "a.go: parsing //go:build line") {
		t.Errorf("diagnostic = %q", diagnostic)
	}
	want := "FAIL\nFAIL\tm/a\t0.00s [setup failed]\nok  \tm/b\t0.00s\nFAIL\n"
	if diff := cmp.Diff(want, report); diff != "" {
		t.Errorf("output mismatch (-want +got):\n%s", diff)
	}
}

// Errors that no package owns end the run instead of failing each package.
func TestTreeOperationalErrors(t *testing.T) {
	boom := errors.New("boom")
	for _, tt := range []struct {
		name   string
		dir    string
		mutate func(*testrun.Options)
	}{
		{"missing root", "testdata/nosuch/...", nil},
		{"no packages", "testdata/tree/gated/...", nil},
		{"bad -run", "testdata/tree/...", func(o *testrun.Options) { o.Run = "(" }},
		{"setup", "testdata/tree/...", func(o *testrun.Options) { o.Setup = func(*minigo.Engine) error { return boom } }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := run(t, tt.dir, tt.mutate)
			if err == nil || errors.Is(err, testrun.ErrFailed) {
				t.Errorf("Run err = %v, want an operational error", err)
			}
			if tt.name == "setup" && !errors.Is(err, boom) {
				t.Errorf("Run err = %v, want it to wrap Setup's", err)
			}
			if got != "" {
				t.Errorf("unexpected report:\n%s", got)
			}
		})
	}
}
