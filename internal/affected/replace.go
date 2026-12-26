package affected

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// replacement is a replace directive that names a directory. Its go.mod may
// declare another module path than the one that imports use.
type replacement struct {
	path string // the module path replaced
	dir  string // absolute
}

// findReplacements reads the replace directives of the modules and of the
// go.work files next to or above them. All of them count for every importer:
// which ones apply depends on the module a test runs from.
func findReplacements(root string, mods []*Module) ([]replacement, error) {
	var files []string
	for _, m := range mods {
		files = append(files, filepath.Join(m.Dir, "go.mod"))
		for d := m.Dir; ; d = filepath.Dir(d) {
			if work := filepath.Join(d, "go.work"); !slices.Contains(files, work) {
				files = append(files, work)
			}
			if d == root || d == filepath.Dir(d) {
				break
			}
		}
	}
	var out []replacement
	for _, f := range files {
		src, err := os.ReadFile(f)
		if os.IsNotExist(err) && filepath.Base(f) == "go.work" {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, parseReplacements(filepath.Dir(f), string(src))...)
	}
	return out, nil
}

// parseReplacements returns the directives of a go.mod or go.work in dir that
// name a directory. A malformed line is left out: nothing loads with it.
func parseReplacements(dir, src string) []replacement {
	var out []replacement
	block := ""
	for line := range strings.Lines(src) {
		toks := modTokens(cutComment(strings.TrimRight(line, "\r\n")))
		if len(toks) == 0 {
			continue
		}
		switch {
		case toks[0] == ")":
			block = ""
			continue
		case block == "" && len(toks) == 2 && toks[1] == "(":
			block = toks[0]
			continue
		case block == "":
			if toks[0] != "replace" {
				continue
			}
			toks = toks[1:]
		case block != "replace":
			continue
		}
		// old [version] => new [version]; a directory has no version
		i := slices.Index(toks, "=>")
		if i < 1 || i+2 != len(toks) {
			continue
		}
		from, to := unquoted(toks[0]), filepath.FromSlash(unquoted(toks[i+1]))
		if !filepath.IsAbs(to) {
			to = filepath.Join(dir, to)
		}
		out = append(out, replacement{path: from, dir: filepath.Clean(to)})
	}
	return out
}

func unquoted(tok string) string {
	if s, err := strconv.Unquote(tok); err == nil {
		return s
	}
	return tok
}

// cutPath returns what follows the module path prefix in an import path, and
// false when path is not the module's.
func cutPath(path, prefix string) (string, bool) {
	rest, ok := strings.CutPrefix(path, prefix)
	if !ok || rest != "" && rest[0] != '/' {
		return "", false
	}
	return strings.TrimPrefix(rest, "/"), true
}
