package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type Step struct {
	Args  []string
	Stdin string
	Files map[string]string
}

type Case struct {
	Name    string
	Steps   []Step
	RootCwd bool
}

type Result struct {
	ExitCode int
	Stdout   string
	Stderr   string
	Err      error
}

var cases = []Case{
	{Name: "wcl", Steps: []Step{{Stdin: "hello world\nsecond line\n"}}},
	{Name: "b64", Steps: []Step{{Args: []string{"encode"}, Stdin: "hello\n"}, {Args: []string{"decode"}, Stdin: "aGVsbG8K"}}},
	{Name: "pick", Steps: []Step{{Args: []string{"foo"}, Stdin: "foo one\nbar\nfoo two\n"}}},
	{Name: "jqp", Steps: []Step{{Args: []string{".users[0].name"}, Stdin: `{"users":[{"name":"alice"},{"name":"bob"}]}`}}},
	{Name: "jot", Steps: []Step{{Args: []string{"-selftest"}}}},
	{Name: "s256", Steps: []Step{{Stdin: "hello\n"}}},
	{Name: "duu", Steps: []Step{{Args: []string{"."}, Files: map[string]string{"a.txt": "12345", "dir/b.txt": "123"}}}},
	{Name: "hs", Steps: []Step{{Args: []string{"-selftest"}}}},
	{Name: "calc", Steps: []Step{{Stdin: "1+2*3\n"}}},
	{Name: "srv", Steps: []Step{{Args: []string{"-selftest"}}}},
	{Name: "runner", Steps: []Step{{Args: []string{"-selftest"}}}},
	{Name: "tpl", Steps: []Step{{Args: []string{"tpl.txt", "data.json"}, Files: map[string]string{"tpl.txt": "hello {{.name}}", "data.json": `{"name":"minigo"}`}}}},
	{Name: "probe-json", Steps: []Step{{}}},
	{Name: "probe-flag", Steps: []Step{{Args: []string{"-name", "minigo", "-n", "3"}}}},
	{Name: "probe-regexp", Steps: []Step{{}}},
	{Name: "probe-select", Steps: []Step{{}}},
	{Name: "probe-method", Steps: []Step{{}}},
	{Name: "probe-shared-ref", Steps: []Step{{}}},
	{Name: "probe-generics", Steps: []Step{{}}},
	{Name: "csvcut", Steps: []Step{{Args: []string{"-f", "1,3"}, Stdin: "a,b,c\n1,2,3\n"}}},
	{Name: "until", Steps: []Step{{Args: []string{"-now", "2026-12-01", "2026-12-03", "2026-11-30"}}}},
	{Name: "pscan", Steps: []Step{{Args: []string{"-selftest"}}}},
	{Name: "freq", Steps: []Step{{Stdin: "Go go go, minigo go!\n"}}},
	{Name: "rmv", Steps: []Step{{Args: []string{"-x", `^a(.+)\.txt$`, "b$1.txt", "aone.txt"}, Files: map[string]string{"aone.txt": "x"}}}},
	{Name: "tabl", Steps: []Step{{Stdin: "name\tage\nalice\t30\nbo\t4\n"}}},
	{Name: "passgen", Steps: []Step{{Args: []string{"-n", "16", "-selfcheck"}}}},
	{Name: "jsonl2csv", Steps: []Step{{Stdin: "{\"a\":1,\"b\":\"x\"}\n{\"a\":2,\"c\":true}\n"}}},
	{Name: "shop", Steps: []Step{{}}, RootCwd: true},
	{Name: "probe-handler", Steps: []Step{{}}},
	{Name: "probe-unmarshal", Steps: []Step{{}}},
	{Name: "probe-walkcb", Steps: []Step{{}}},
	{Name: "probe-sortl", Steps: []Step{{}}},
	{Name: "probe-embblank", Steps: []Step{{}}},
	{Name: "recheck-bitops", Steps: []Step{{}}},
	{Name: "recheck-embed", Steps: []Step{{}}},
	{Name: "recheck-gonil", Steps: []Step{{}}},
	{Name: "recheck-jsontag", Steps: []Step{{}}},
	{Name: "recheck-method", Steps: []Step{{}}},
	{Name: "recheck-partapp", Steps: []Step{{}}},
	{Name: "recheck-sortfunc", Steps: []Step{{}}},
}

func main() {
	var (
		match   = flag.String("case", "", "regular expression selecting case names")
		mini    = flag.String("minigo", "", "path to minigo binary (built when empty)")
		verbose = flag.Bool("v", false, "print oracle and minigo output on mismatch")
		list    = flag.Bool("list", false, "list cases")
	)
	flag.Parse()
	root, err := os.Getwd()
	check(err)
	selected := selectCases(*match)
	if *list {
		for _, c := range selected {
			fmt.Println(c.Name)
		}
		return
	}
	if len(selected) == 0 {
		check(errors.New("no cases selected"))
	}
	work, err := os.MkdirTemp("", "gomsandbox-")
	check(err)
	defer os.RemoveAll(work)
	if *mini == "" {
		*mini = filepath.Join(work, "minigo")
		check(runHost(context.Background(), root, nil, "go", "build", "-o", *mini, "./cmd/minigo"))
	}
	failures := 0
	for _, c := range selected {
		verdict, detail := runCase(root, work, *mini, c)
		fmt.Printf("%-7s %s%s\n", verdict, c.Name, detail)
		if verdict != "PASS" {
			failures++
			if *verbose {
				fmt.Println(detail)
			}
		}
	}
	if failures > 0 {
		fmt.Printf("FAIL %d/%d cases\n", failures, len(selected))
		os.Exit(1)
	}
	fmt.Printf("PASS %d cases\n", len(selected))
}

func selectCases(expr string) []Case {
	if expr == "" {
		return cases
	}
	re, err := regexp.Compile(expr)
	check(err)
	var out []Case
	for _, c := range cases {
		if re.MatchString(c.Name) {
			out = append(out, c)
		}
	}
	return out
}

func runCase(root, work, minigo string, c Case) (string, string) {
	caseDir := filepath.Join(root, "testdata", "gomsandbox", "cases", c.Name)
	oracleBin := filepath.Join(work, "oracle-"+c.Name)
	if err := runHost(context.Background(), root, nil, "go", "build", "-o", oracleBin, "./testdata/gomsandbox/cases/"+c.Name); err != nil {
		return "BROKEN", ": oracle build failed: " + err.Error()
	}
	var details []string
	for i, step := range c.Steps {
		cwd := ""
		if c.RootCwd {
			cwd = root
		}
		want := executeCase(caseDir, oracleBin, nil, step, cwd)
		got := executeCase(caseDir, minigo, []string{"run", caseDir, "--"}, step, cwd)
		label := fmt.Sprintf("step%d", i+1)
		if want.Err != nil {
			return "BROKEN", fmt.Sprintf(": %s oracle failed: %v", label, want.Err)
		}
		if want.ExitCode != 0 || want.Stderr != "" {
			return "BROKEN", fmt.Sprintf(": %s oracle exit=%d stderr=%q", label, want.ExitCode, want.Stderr)
		}
		if sameResult(want, got) {
			continue
		}
		class := "DIFF"
		if got.ExitCode != 0 || strings.Contains(got.Stderr, "runtime trap") || strings.Contains(got.Stdout, "runtime trap") {
			class = "TRAP"
		}
		details = append(details, fmt.Sprintf(": %s oracle=(exit=%d stdout=%q stderr=%q) minigo=(exit=%d stdout=%q stderr=%q err=%v)", label, want.ExitCode, want.Stdout, want.Stderr, got.ExitCode, got.Stdout, got.Stderr, got.Err))
		return class, strings.Join(details, "")
	}
	return "PASS", ""
}

func sameResult(a, b Result) bool {
	return a.ExitCode == b.ExitCode && a.Stdout == b.Stdout && a.Stderr == b.Stderr && b.Err == nil
}

func executeCase(caseDir, binary string, prefix []string, step Step, rootCwd string) Result {
	dir, err := os.MkdirTemp("", "gomsandbox-case-")
	if err != nil {
		return Result{Err: err}
	}
	defer os.RemoveAll(dir)
	for name, body := range step.Files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return Result{Err: err}
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			return Result{Err: err}
		}
	}
	args := append(append([]string{binary}, prefix...), step.Args...)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = dir
	if rootCwd != "" {
		cmd.Dir = rootCwd
	}
	cmd.Stdin = strings.NewReader(step.Stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			return Result{Err: err, Stdout: stdout.String(), Stderr: stderr.String()}
		}
	}
	return Result{ExitCode: code, Stdout: stdout.String(), Stderr: stderr.String(), Err: nil}
}

func runHost(ctx context.Context, dir string, stdin io.Reader, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Stdin = stdin
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %w\n%s", name, strings.Join(args, " "), err, out)
	}
	return nil
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "gomsandbox:", err)
		os.Exit(1)
	}
}
