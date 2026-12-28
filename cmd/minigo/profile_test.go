package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestRunProfiles: --cpuprofile / --memprofile write gzipped pprof
// profiles, also when the script ends with os.Exit(N).
func TestRunProfiles(t *testing.T) {
	cases := []struct {
		name    string
		body    string
		wantErr string
	}{
		{"ok", "", ""},
		{"exit", "os.Exit(3)", "exit status 3"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			src := "package main\n\nimport \"os\"\n\nvar _ = os.Args\n\nfunc main() {\n\ts := 0\n\tfor i := range 1000 {\n\t\ts += i\n\t}\n\t_ = s\n\t" + c.body + "\n}\n"
			if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module prof\n\ngo 1.26.0\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
			cpu, mem := filepath.Join(dir, "cpu.pprof"), filepath.Join(dir, "mem.pprof")
			err := run(context.Background(), []string{dir, "--cpuprofile", cpu, "--memprofile=" + mem})
			gotErr := ""
			if err != nil {
				gotErr = err.Error()
			}
			if c.wantErr == "" && gotErr != "" || !strings.Contains(gotErr, c.wantErr) {
				t.Fatalf("run error = %q, want %q", gotErr, c.wantErr)
			}
			for _, p := range []string{cpu, mem} {
				b, err := os.ReadFile(p)
				if err != nil {
					t.Fatal(err)
				}
				// pprof profiles are gzip-compressed protobufs
				if diff := cmp.Diff(true, bytes.HasPrefix(b, []byte{0x1f, 0x8b})); diff != "" {
					t.Errorf("%s is not a gzipped profile (-want +got):\n%s", filepath.Base(p), diff)
				}
			}
		})
	}
}

// TestTestProfiles: minigo test accepts the same profile flags as run.
func TestTestProfiles(t *testing.T) {
	t.Setenv("MINIGO_CPUPROFILE", "")
	t.Setenv("MINIGO_MEMPROFILE", "")
	t.Setenv("MINIGO_SCRIPTPROFILE", "")
	dir := t.TempDir()
	files := map[string]string{
		"go.mod": "module prof\n\ngo 1.26.0\n",
		"x.go":   "package prof\n",
		"x_test.go": `package prof

import "testing"

func TestWork(t *testing.T) {
	s := 0
	for i := range 1000 {
		s += i
	}
	if s < 0 {
		t.Fatal(s)
	}
}
`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// runTest writes the go-test-like report to os.Stdout.
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	cpu, mem, script := filepath.Join(dir, "cpu.pprof"), filepath.Join(dir, "mem.pprof"), filepath.Join(dir, "script.pprof")
	runErr := runTest(context.Background(), []string{dir, "--cpuprofile", cpu, "--memprofile=" + mem, "--scriptprofile", script})
	os.Stdout = old
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, r)
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if runErr != nil {
		t.Fatal(runErr)
	}
	for _, p := range []string{cpu, mem, script} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(true, bytes.HasPrefix(b, []byte{0x1f, 0x8b})); diff != "" {
			t.Errorf("%s is not a gzipped profile (-want +got):\n%s", filepath.Base(p), diff)
		}
	}
}
