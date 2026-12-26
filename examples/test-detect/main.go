// Command test-detect lists packages affected by changed .go files for CI.
//
//	test-detect [flags] [changed.go ...]
//	git diff --name-only | test-detect -stdin
//
// It follows reverse dependencies within the repository without resolving
// external modules or using the network.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/podhmo/minigo/internal/affected"
)

func main() {
	os.Exit(runMain(context.Background(), os.Args[1:]))
}

type regexList []*regexp.Regexp

func (l *regexList) String() string { return fmt.Sprint([]*regexp.Regexp(*l)) }
func (l *regexList) Set(s string) error {
	re, err := regexp.Compile(s)
	if err != nil {
		return err
	}
	*l = append(*l, re)
	return nil
}

func runMain(ctx context.Context, argv []string) int {
	fs := flag.NewFlagSet("test-detect", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	root := fs.String("root", ".", "repository root to scan")
	format := fs.String("format", "pkg", "output format: pkg|space|dir|json")
	stdin := fs.Bool("stdin", false, "read changed file paths from stdin (one per line)")
	includeUntested := fs.Bool("include-untested", false, "also list packages without _test.go files")
	onUnresolved := fs.String("on-unresolved", "warn", "what to do when an input cannot be resolved to a scanned package: warn (skip it with a warning) or all (list every package — the safe choice for CI)")
	verbose := fs.Bool("verbose", false, "report scan stats on stderr")
	var excludes regexList
	fs.Var(&excludes, "exclude", "regexp matching import paths to drop from output (repeatable)")
	if err := fs.Parse(argv); err != nil {
		return 2
	}

	changed := fs.Args()
	// flag.Parse stops at the first positional argument, so a flag placed
	// after file paths lands in changed and — not ending in .go — would be
	// ignored silently. Reject it instead of answering in the wrong
	// format. A "--" — consumed by flag parsing or left in changed as a
	// literal — exempts genuinely odd file names (e.g. "-weird.go"), but
	// a token spelling a real flag is a mistake even there.
	afterDD := len(changed)
	if i := slices.Index(changed, "--"); i >= 0 {
		afterDD = i + 1
	} else if i := slices.Index(argv, "--"); i >= 0 {
		afterDD = len(changed) - (len(argv) - i - 1)
	}
	for i, a := range changed {
		if a == "--" || !strings.HasPrefix(a, "-") {
			continue
		}
		if i >= afterDD && !namesFlag(fs, a) {
			continue
		}
		fmt.Fprintf(os.Stderr, "test-detect: %q looks like a flag but follows a file argument; put flags before file paths (or use -- for unusual file names)\n", a)
		return 2
	}
	if *stdin || len(changed) == 0 {
		lines, err := readLines(os.Stdin)
		if err != nil {
			fmt.Fprintln(os.Stderr, "test-detect: reading stdin:", err)
			return 1
		}
		changed = append(changed, lines...)
	}

	absRoot, err := absPath(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "test-detect:", err)
		return 1
	}
	if info, err := os.Stat(absRoot); err != nil {
		fmt.Fprintf(os.Stderr, "test-detect: -root %s: %v\n", *root, err)
		return 1
	} else if !info.IsDir() {
		fmt.Fprintf(os.Stderr, "test-detect: -root %s is not a directory\n", *root)
		return 1
	}
	// The tree walk uses Lstat and never descends through a symlink, so
	// a symlinked -root would scan nothing and report "no go.mod found".
	// Resolve it up front.
	if resolved, err := filepath.EvalSymlinks(absRoot); err != nil {
		fmt.Fprintf(os.Stderr, "test-detect: -root %s: %v\n", *root, err)
		return 1
	} else {
		absRoot = resolved
	}

	var onUnresolvedAll bool
	switch *onUnresolved {
	case "warn":
	case "all":
		onUnresolvedAll = true
	default:
		fmt.Fprintf(os.Stderr, "test-detect: -on-unresolved must be warn or all, got %q\n", *onUnresolved)
		return 2
	}

	d, err := affected.Detect(absRoot, changed, affected.Options{
		IncludeUntested: *includeUntested,
		Exclude:         excludes,
		OnUnresolvedAll: onUnresolvedAll,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "test-detect:", err)
		return 1
	}

	for _, w := range d.Warnings {
		fmt.Fprintln(os.Stderr, "test-detect: warning:", w)
	}
	if *verbose {
		s := d.Stats
		fmt.Fprintf(os.Stderr, "test-detect: %d module(s), %d file(s), %d edge(s), %d affected (%d dropped) in %s\n",
			s.Modules, s.Files, s.Edges, len(d.Packages), len(d.Dropped), s.Elapsed)
		for _, p := range d.Dropped {
			fmt.Fprintf(os.Stderr, "test-detect: dropped %s\n", p.ImportPath)
		}
	}

	out, err := render(d, *format)
	if err != nil {
		fmt.Fprintln(os.Stderr, "test-detect:", err)
		return 2
	}
	// a lost write would read as "nothing to test"
	if _, err := os.Stdout.Write(out); err != nil {
		fmt.Fprintln(os.Stderr, "test-detect:", err)
		return 1
	}
	return 0
}

// namesFlag reports whether arg — a positional token flag parsing left
// alone — spells a defined flag name, a strong sign it was meant as a
// flag rather than as a file name.
func namesFlag(fs *flag.FlagSet, arg string) bool {
	name := strings.TrimLeft(arg, "-")
	if i := strings.IndexByte(name, '='); i >= 0 {
		name = name[:i]
	}
	if name == "h" || name == "help" {
		return true
	}
	return fs.Lookup(name) != nil
}

func readLines(f *os.File) ([]string, error) {
	var lines []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	return lines, sc.Err()
}

func absPath(p string) (string, error) {
	return filepath.Abs(p)
}
