package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestRunREPLMultiLine(t *testing.T) {
	in := strings.NewReader(strings.Join([]string{
		"func f() int {",
		"return 41 + 1",
		"}",
		"f()",
		"x := []int{",
		"1,",
		"2,",
		"}",
		"x[1]",
		"s := `a", // multi-line raw string literal
		"b`",
		"s",
		"/* hi", // multi-line block comment
		"there */",
		"7",
		":exit",
	}, "\n") + "\n")
	var out bytes.Buffer
	if err := runREPL(context.Background(), in, &out); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{".. ", "42", "2", "a\nb", "7"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q\n---\n%s", want, got)
		}
	}
}

func TestRunREPLBindings(t *testing.T) {
	in := strings.NewReader(":bindings encoding/\n:exit\n")
	var out bytes.Buffer
	if err := runREPL(context.Background(), in, &out); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if !strings.Contains(got, "encoding/json\n") {
		t.Errorf("output missing encoding/json\n---\n%s", got)
	}
	for _, unwanted := range []string{"fmt\n", "encoding/base32\n"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("output must not contain %q\n---\n%s", unwanted, got)
		}
	}
}

func TestRunREPLPrintGoSyntax(t *testing.T) {
	in := strings.NewReader("type P struct{ S string; L []int }\n:dump P{S: \"x\"}\n:p\n:p _1\n_1\n:exit\n")
	var out bytes.Buffer
	if err := runREPL(context.Background(), in, &out); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	// :dump, then its :p alias on the remembered result
	if n := strings.Count(got, `repl.P{S:"x", L:[]int(nil)}`+"\n"); n != 2 {
		t.Errorf("Go-syntax lines = %d, want 2\n---\n%s", n, got)
	}
	for _, want := range []string{
		"usage: :dump <expr>\n",
		"{x []int(nil)}\n", // :p results are remembered like any other
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q\n---\n%s", want, got)
		}
	}
}

func TestRunREPLLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fib.go")
	src := "package main\nfunc Fib(n int) int {\n\tif n < 2 {\n\t\treturn n\n\t}\n\treturn Fib(n-1) + Fib(n-2)\n}\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	in := strings.NewReader(":load " + strconv.Quote(path) + "\nFib(10)\n:load\n:unload " + strconv.Quote(path) + "\nFib(10)\n:unload " + strconv.Quote(path) + "\n:exit\n")
	var out bytes.Buffer
	if err := runREPL(context.Background(), in, &out); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"loaded " + path, "55", path + "\n", "unloaded " + path, "undefined: Fib", "is not loaded"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q\n---\n%s", want, got)
		}
	}
}

// The shebang-compatible prologue is a shell contract, but the CLI side
// it depends on is simple: with `--`, script arguments reach os.Args
// unchanged after the script path.
func TestRunShebangScriptArgs(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "args.txt")
	script := filepath.Join(dir, "script.go")
	src := "///usr/bin/env minigo \"$0\" -- \"$@\"; exit\n" +
		"package main\n\n" +
		"import (\n\t\"os\"\n\t\"strings\"\n)\n\n" +
		"func main() {\n" +
		"\t_ = os.WriteFile(" + strconv.Quote(out) + ", []byte(strings.Join(os.Args, \"\\n\")), 0o644)\n" +
		"}\n"
	if err := os.WriteFile(script, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run(context.Background(), []string{script, "--", "a", "b"}); err != nil {
		t.Fatal(err)
	}
	gotBytes, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{script, "a", "b"}, "\n")
	if diff := cmp.Diff(want, string(gotBytes)); diff != "" {
		t.Errorf("script os.Args (-want +got):\n%s", diff)
	}
}

func TestRunFullTraceFlag(t *testing.T) {
	t.Setenv("MINIGO_TRACEBACK", "")
	dir := t.TempDir()
	script := filepath.Join(dir, "main.go")
	src := "package main\nimport (\n\t\"os\"\n\t\"strings\"\n)\nfunc main() {\n\tos.Unsetenv(\"MINIGO_TRACEBACK\")\n\t_ = strings.Repeat(\"a\", -1)\n}\n"
	if err := os.WriteFile(script, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	err := run(context.Background(), []string{script, "--src", "strings", "--full-trace"})
	if err == nil {
		t.Fatal("expected strings.Repeat to panic")
	}
	if got := err.Error(); !strings.Contains(got, "/strings/strings.go") {
		t.Errorf("--full-trace did not show interpreted stdlib frames:\n%s", got)
	}
}

// `minigo run a.go b.go` runs the file list as one program.
func TestRunFileList(t *testing.T) {
	dir := filepath.Join("testdata", "multifile")
	files := []string{filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")}
	if err := run(context.Background(), append([]string{}, files...)); err != nil {
		t.Fatal(err)
	}
}

// A directory-only program does not need the go command. Run it in a
// helper process because the locator memoizes successful `go env` lookups
// per process.
func TestRunWithoutGoOnPath(t *testing.T) {
	const marker = "MINIGO_TEST_RUN_WITHOUT_GO"
	if os.Getenv(marker) == "1" {
		if err := os.Chdir(os.Getenv(marker + "_DIR")); err != nil {
			t.Fatal(err)
		}
		if err := run(context.Background(), []string{"main.go"}); err != nil {
			t.Fatal(err)
		}
		return
	}
	if os.Getenv(marker) == "unbound-stdlib" {
		if err := os.Chdir(os.Getenv(marker + "_DIR")); err != nil {
			t.Fatal(err)
		}
		err := run(context.Background(), []string{"importer.go"})
		if err == nil {
			t.Fatal("run importer.go: want an error")
		}
		if !strings.Contains(err.Error(), "standard-library source is unavailable") {
			t.Fatalf("run importer.go error mismatch: %v", err)
		}
		println("saw-goroot-error")
		return
	}

	dir := t.TempDir()
	files := map[string]string{
		"go.mod":      "module example.com/r\n\ngo 1.26.0\n",
		"main.go":     "package main\n\nfunc main() { println(\"hi\") }\n",
		"importer.go": "package main\n\nimport _ \"net/http\"\n\nfunc main() {}\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	emptyBin := filepath.Join(dir, "bin")
	if err := os.Mkdir(emptyBin, 0o755); err != nil {
		t.Fatal(err)
	}

	runHelper := func(mode, want string) {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run=^TestRunWithoutGoOnPath$")
		cmd.Env = append(os.Environ(),
			marker+"="+mode,
			marker+"_DIR="+dir,
			"PATH="+emptyBin,
			"GOROOT="+filepath.Join(dir, "missing-goroot"),
		)
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("helper process (%s): %v\n%s", mode, err, output)
		}
		if got := string(output); !strings.Contains(got, want) {
			t.Errorf("helper output (%s) missing %q:\n%s", mode, want, got)
		}
	}
	runHelper("1", "hi")
	runHelper("unbound-stdlib", "saw-goroot-error")
}

const (
	exitContractHelperEnv = "MINIGO_TEST_EXIT_CONTRACT_HELPER"
	exitContractScriptEnv = "MINIGO_TEST_EXIT_CONTRACT_SCRIPT"
	exitContractModeEnv   = "MINIGO_TEST_EXIT_CONTRACT_MODE"
)

func TestExitContractHelper(t *testing.T) {
	if os.Getenv(exitContractHelperEnv) != "1" {
		return
	}
	args := []string{"minigo"}
	if os.Getenv(exitContractModeEnv) != "shorthand" {
		args = append(args, "run")
	}
	os.Args = append(args, os.Getenv(exitContractScriptEnv))
	main()
}

func TestRunExitContract(t *testing.T) {
	cases := []struct {
		name    string
		src     string
		mode    string
		want    int
		wantErr string
	}{
		{"panic", "package main\nfunc main() { panic(\"boom\") }\n", "", 2, "panic: boom"},
		{"shorthand-panic", "package main\nfunc main() { panic(\"boom\") }\n", "shorthand", 2, "panic: boom"},
		{"trap", "package main\nimport \"fmt\"\nfunc main() { fmt.Missing() }\n", "", 3, "runtime trap: undefined: fmt.Missing"},
		{"exit3", "package main\nimport \"os\"\nfunc main() { os.Exit(3) }\n", "", 3, "exit status 3"},
		{"exit0", "package main\nimport \"os\"\nfunc main() { os.Exit(0) }\n", "", 0, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			script := filepath.Join(dir, "main.go")
			if err := os.WriteFile(script, []byte(tc.src), 0o644); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestExitContractHelper$")
			cmd.Env = append(os.Environ(),
				exitContractHelperEnv+"=1",
				exitContractScriptEnv+"="+script,
				exitContractModeEnv+"="+tc.mode,
			)
			out, err := cmd.CombinedOutput()
			code := 0
			if err != nil {
				exitErr, ok := err.(*exec.ExitError)
				if !ok {
					t.Fatalf("helper process: %v\n%s", err, out)
				}
				code = exitErr.ExitCode()
			}
			if code != tc.want {
				t.Errorf("exit code = %d, want %d\n%s", code, tc.want, out)
			}
			if tc.wantErr != "" && !strings.Contains(string(out), tc.wantErr) {
				t.Errorf("helper output missing %q:\n%s", tc.wantErr, out)
			}
		})
	}
}
