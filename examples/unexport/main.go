// Command unexport finds exported package-level symbols of a Go module
// that no other package of the module refers to, and unexports them.
//
//	unexport [-w] [-v] [-C dir] [-ignore pattern]... [-ignore-name regex]... [-enum] [-nested=false] [-api=false] [pattern ...]
//
//	-w        rewrite the files (default: only report)
//	-v        also list the symbols that keep their names, with the reason
//	-C dir    a directory inside the module (default .)
//	-nested   also count references from nested modules under the root
//	-ignore pattern
//	          never rewrite (or report) the symbols of these packages, as
//	          if each carried //unexport:ignore; their references still
//	          count. Repeatable, same pattern syntax as below.
//	-ignore-name regex
//	          never rewrite (or report) the symbols whose name matches, as
//	          if each carried //unexport:ignore; references to them still
//	          count. Repeatable. "^(New|With)" keeps factory functions and
//	          functional options exported.
//	-enum     treat enum-like constants as public interface: a type with
//	          constants of its own keeps its name, and so do they
//	-api      keep types that the remaining exported API mentions, so no
//	          exported func returns a type its callers cannot name
//	          (packages under internal/ and package main are exempt)
//	pattern   package directories whose symbols are considered, relative
//	          to the current directory; "dir/..." includes subdirectories.
//	          References are always collected from the whole module.
//
// Only the main module is read. Imports that name no package of the
// module are matched by path and never located, so neither the module
// cache nor go.sum is needed; vendor/ is read only for files importing
// the module. Methods and struct fields are out of scope: telling their
// uses apart needs type information.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(argv []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("unexport", flag.ContinueOnError)
	fs.SetOutput(stderr)
	write := fs.Bool("w", false, "rewrite the files instead of only reporting")
	verbose := fs.Bool("v", false, "also list symbols that keep their names, with the reason")
	dir := fs.String("C", ".", "a directory inside the module to analyse")
	nested := fs.Bool("nested", true, "also count references from nested modules under the module root")
	enum := fs.Bool("enum", false, "keep enum-like types and their constants exported, as public interface")
	api := fs.Bool("api", true, "keep types the remaining exported API mentions (internal/ and main packages are exempt)")
	var ignores patternList
	fs.Var(&ignores, "ignore", "package pattern whose symbols are never rewritten (repeatable); its references still count")
	var ignoreNames patternList
	fs.Var(&ignoreNames, "ignore-name", "regexp matching names of symbols that are never rewritten (repeatable); references to them still count")
	if err := fs.Parse(argv); err != nil {
		return 2
	}
	m, err := Load(*dir, Options{Nested: *nested, KeepAPI: *api, KeepEnums: *enum})
	if err != nil {
		fmt.Fprintln(stderr, "unexport:", err)
		return 1
	}
	match, err := matcher(fs.Args())
	if err != nil {
		fmt.Fprintln(stderr, "unexport:", err)
		return 2
	}
	ignore, err := matcher(ignores)
	if err != nil {
		fmt.Fprintln(stderr, "unexport:", err)
		return 2
	}
	ignoreName, err := nameMatcher(ignoreNames)
	if err != nil {
		fmt.Fprintln(stderr, "unexport:", err)
		return 2
	}
	plan := m.Analyze(match, ignore, ignoreName)

	n := 0
	for _, c := range plan.Candidates {
		if c.Keep == nil {
			n++
			fmt.Fprintf(stdout, "%s: %s %s -> %s (%d refs)\n", m.rel(c.Pos), c.Kind, c.Sym, c.NewName, c.Refs())
		} else if *verbose {
			at := ""
			if c.Keep.At != "" {
				at = " (" + c.Keep.At + ")"
			}
			fmt.Fprintf(stdout, "%s: keep %s %s: %s%s\n", m.rel(c.Pos), c.Kind, c.Sym, c.Keep.Why, at)
		}
	}
	if !*write {
		fmt.Fprintf(stderr, "%d of %d exported symbols can be unexported (run with -w to rewrite)\n", n, len(plan.Candidates))
		return 0
	}
	changed, err := plan.Apply()
	for _, f := range changed {
		fmt.Fprintln(stderr, "wrote", f)
	}
	if err != nil {
		fmt.Fprintln(stderr, "unexport:", err)
		return 1
	}
	fmt.Fprintf(stderr, "unexported %d symbols in %d files\n", n, len(changed))
	return 0
}

// matcher turns directory patterns into a filter on absolute package
// directories. No pattern selects everything.
func matcher(patterns []string) (func(string) bool, error) {
	if len(patterns) == 0 {
		return nil, nil
	}
	type pat struct {
		dir  string
		tree bool
	}
	var pats []pat
	for _, p := range patterns {
		tree := false
		if p == "..." || strings.HasSuffix(p, "/...") {
			tree = true
			p = strings.TrimSuffix(strings.TrimSuffix(p, "..."), "/")
			if p == "" {
				p = "."
			}
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, err
		}
		if r, err := filepath.EvalSymlinks(abs); err == nil {
			abs = r
		}
		pats = append(pats, pat{abs, tree})
	}
	return func(dir string) bool {
		for _, p := range pats {
			if dir == p.dir || (p.tree && strings.HasPrefix(dir, p.dir+string(filepath.Separator))) {
				return true
			}
		}
		return false
	}, nil
}

// nameMatcher compiles name regexps into a filter returning the pattern
// that matched a symbol name, or "". No pattern selects nothing.
func nameMatcher(patterns []string) (func(string) string, error) {
	if len(patterns) == 0 {
		return nil, nil
	}
	var res []*regexp.Regexp
	for _, p := range patterns {
		re, err := regexp.Compile(p)
		if err != nil {
			return nil, err
		}
		res = append(res, re)
	}
	return func(name string) string {
		for _, re := range res {
			if re.MatchString(name) {
				return re.String()
			}
		}
		return ""
	}, nil
}

// patternList is a repeatable flag.
type patternList []string

func (l *patternList) String() string { return strings.Join(*l, ",") }

func (l *patternList) Set(v string) error {
	*l = append(*l, v)
	return nil
}
