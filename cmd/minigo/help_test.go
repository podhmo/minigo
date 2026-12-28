package main

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestHelpTopics(t *testing.T) {
	var got []string
	for k := range helps {
		got = append(got, k)
	}
	sort.Strings(got)
	want := []string{"", "discovery", "env", "examples", "gen-intrinsics", "inspect", "repl", "run", "test", "version", "vet"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("help topics mismatch (-want +got):\n%s", diff)
	}
}

func TestSubcommandArgs(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		call func() error
		want string // "help", "usage", or "" for neither
	}{
		{"run -h", func() error { return run(ctx, []string{"-h"}) }, "help"},
		{"run ref --help", func() error { return run(ctx, []string{"./x", "--help"}) }, "help"},
		{"run", func() error { return run(ctx, nil) }, "usage"},
		{"run unknown flag", func() error { return run(ctx, []string{"./x", "-x"}) }, "usage"},
		{"run --entry", func() error { return run(ctx, []string{"./x", "--entry"}) }, "usage"},
		{"run --cpuprofile", func() error { return run(ctx, []string{"./x", "--cpuprofile"}) }, "usage"},
		{"run --memprofile", func() error { return run(ctx, []string{"./x", "--memprofile"}) }, "usage"},
		{"run --tags", func() error { return run(ctx, []string{"./x", "--tags"}) }, "usage"},
		{"run --tags entry", func() error { return run(ctx, []string{"--tags", "a, story", "./testdata/tagged", "Story"}) }, ""},
		{"run --tags= entry", func() error { return run(ctx, []string{"./testdata/tagged", "--entry", "Story", "--tags=story"}) }, ""},
		{"vet -h", func() error { return vet(ctx, []string{"-h"}) }, "help"},
		{"vet", func() error { return vet(ctx, nil) }, "usage"},
		{"vet two refs", func() error { return vet(ctx, []string{"a", "b"}) }, "usage"},
		{"inspect", func() error { return inspect(ctx, nil) }, "usage"},
		{"inspect -h", func() error { return inspect(ctx, []string{"-h"}) }, "help"},
		{"inspect def -h", func() error { return inspect(ctx, []string{"def", "-h"}) }, "help"},
		{"inspect unknown", func() error { return inspect(ctx, []string{"nope", "X"}) }, "usage"},
		{"inspect def", func() error { return inspect(ctx, []string{"def"}) }, "usage"},
		{"inspect symbols two", func() error { return inspect(ctx, []string{"symbols", "a", "b"}) }, "usage"},
		{"inspect symbols --limit bad", func() error { return inspect(ctx, []string{"symbols", "a", "--limit", "-1"}) }, "usage"},
		{"inspect refs --in", func() error { return inspect(ctx, []string{"refs", "a", "--in"}) }, "usage"},
		{"inspect outline --in", func() error { return inspect(ctx, []string{"outline", "a", "--in", "fmt"}) }, "usage"},
		{"inspect def --limit", func() error { return inspect(ctx, []string{"def", "a", "--limit", "1"}) }, "usage"},
		{"inspect doc --also-tags", func() error { return inspect(ctx, []string{"doc", "a", "--also-tags", "story"}) }, "usage"},
		{"inspect def --also-tags", func() error {
			return inspect(ctx, []string{"def", "--also-tags", "story", "./testdata/tagged.Story"})
		}, ""},
		{"inspect refs --also-tags empty", func() error { return inspect(ctx, []string{"refs", "a", "--also-tags="}) }, "usage"},
		{"inspect symbols --also-tags", func() error {
			return inspect(ctx, []string{"symbols", "--in", "./testdata/tagged", "--also-tags", "story", "Story"})
		}, ""},
		{"gen-intrinsics -h", func() error { return genIntrinsics(ctx, []string{"-h"}) }, "help"},
		{"gen-intrinsics", func() error { return genIntrinsics(ctx, nil) }, "usage"},
		{"repl -h", func() error { return replArgs([]string{"-h"}) }, "help"},
		{"repl x", func() error { return replArgs([]string{"x"}) }, "usage"},
		{"repl", func() error { return replArgs(nil) }, ""},
		{"version -h", func() error { return version([]string{"-h"}) }, "help"},
		{"version x", func() error { return version([]string{"x"}) }, "usage"},
		{"test -h", func() error { return runTest(ctx, []string{"-h"}) }, "help"},
		{"test two dirs", func() error { return runTest(ctx, []string{"a", "b"}) }, "usage"},
		{"test unknown flag", func() error { return runTest(ctx, []string{"-nope"}) }, "usage"},
		{"test --empty and --src", func() error { return runTest(ctx, []string{"--empty=a/b", "--src", "a/b"}) }, "usage"},
		{"test --changed-since empty", func() error { return runTest(ctx, []string{"--changed-since="}) }, "usage"},
		{"test -run missing", func() error { return runTest(ctx, []string{"-run"}) }, "usage"},
		{"test --cpuprofile missing", func() error { return runTest(ctx, []string{"--cpuprofile"}) }, "usage"},
		{"test --memprofile missing", func() error { return runTest(ctx, []string{"--memprofile"}) }, "usage"},
		{"test --scriptprofile missing", func() error { return runTest(ctx, []string{"--scriptprofile"}) }, "usage"},
		{"test -count bad", func() error { return runTest(ctx, []string{"-count", "x", "./testdata"}) }, "usage"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.call()
			got := ""
			switch {
			case errors.Is(err, errHelp):
				got = "help"
			case errors.As(err, new(*usageError)):
				got = "usage"
			case err != nil:
				got = "other: " + err.Error()
			}
			if diff := cmp.Diff(c.want, got); diff != "" {
				t.Errorf("error kind mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestHelpTopic(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"help"}, ""},
		{[]string{"help", "run"}, "run"},
		{[]string{"help", "examples"}, "examples"},
		{[]string{"help", "env"}, "env"},
		{[]string{"help", "discovery"}, "discovery"},
		{[]string{"-h", "discovery"}, "discovery"},
		{[]string{"--help", "run"}, "run"},
		{[]string{"help", "-h"}, ""},
		{[]string{"help", "--help"}, ""},
	} {
		if diff := cmp.Diff(tc.want, helpTopic(tc.args)); diff != "" {
			t.Errorf("helpTopic(%v) mismatch (-want +got):\n%s", tc.args, diff)
		}
	}
}

func TestDiscoveryHelpUsesCanonicalLinks(t *testing.T) {
	for _, want := range []string{
		"https://github.com/podhmo/minigo/tree/main/skills/minigo-agent-guide",
		"https://github.com/podhmo/minigo/tree/main/examples",
		"https://github.com/podhmo/minigo/tree/main/docs/ja",
		"not embedded in this binary",
	} {
		if !strings.Contains(helps["discovery"], want) {
			t.Errorf("discovery help does not contain %q", want)
		}
	}
}

func TestHelpCarriesCLIOperationalFacts(t *testing.T) {
	for _, tc := range []struct {
		topic string
		want  string
	}{
		{"run", "Executable-script prologue"},
		{"run", "os.Args[1:]"},
		{"repl", ":doc <pkg>[.<sym>]"},
		{"repl", "a bound package may expose fewer symbols"},
		{"vet", "without running it"},
		{"gen-intrinsics", "not runtime reflection"},
	} {
		if !strings.Contains(helps[tc.topic], tc.want) {
			t.Errorf("helps[%q] does not contain %q", tc.topic, tc.want)
		}
	}
}

func TestErrorGuidance(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"nested module", errors.New("directory refs do not retarget the module context"), "run minigo from inside the module"},
		{"runtime trap", errors.New("runtime trap: unsupported syntax"), "not a whole-program compile failure"},
		{"runtime trap undefined", errors.New("runtime trap: undefined: fmt.Missing"), "first check whether the script name is misspelled"},
		{"default entry missing", errors.New("undefined: main.main"), "pass the intended function name"},
		{"default entry missing before traceback", errors.New("undefined: main.main\nTraceback"), "pass the intended function name"},
		{"default entry missing with candidate", errors.New("undefined: main.main (did you mean `Main`?)\nTraceback"), "pass the intended function name"},
		{"typed entry function", errors.New("undefined: main.mainTask"), "first check whether the script name is misspelled"},
		{"package policy", errors.New("runtime trap: import fmt: minigo: import of \"fmt\" denied by package policy"), "package-policy rejection"},
		{"package policy target", errors.New("minigo: import of \"example.com/p\" denied by package policy"), "package-policy rejection"},
		{"package policy blank import", errors.New("initialize import \"fmt\": minigo: import of \"fmt\" denied by package policy"), "package-policy rejection"},
		{"package policy dot import", errors.New("runtime trap: dot import fmt: minigo: import of \"fmt\" denied by package policy"), "package-policy rejection"},
		{"panic mentions policy phrase", errors.New("panic: denied by package policy"), ""},
		{"panic mentions generated policy error", errors.New("panic: minigo: import of \"fmt\" denied by package policy"), ""},
		{"undefined", errors.New("undefined: fmt.Missing"), "gen-intrinsics"},
		{"ordinary", errors.New("ordinary failure"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := errorGuidance(tc.err.Error())
			if tc.want == "" {
				if got != "" {
					t.Fatalf("errorGuidance() = %q, want empty", got)
				}
				return
			}
			if !strings.Contains(got, tc.want) || !strings.Contains(got, "minigo help discovery") {
				t.Fatalf("errorGuidance() = %q, want %q and discovery pointer", got, tc.want)
			}
		})
	}
}
