package filepath

import (
	"os"
	"path/filepath"
	stdruntime "runtime"
	"sort"
	"strings"

	intbind "github.com/podhmo/minigo/internal/bind"
	"github.com/podhmo/minigo/internal/pathspelling"
)

// spelledGlob is filepath.Glob except that directory traversal keeps the
// caller's spelling. filepath.Join inside the host glob cleans dot-dot
// before the kernel has resolved earlier symlinks; recursive wildcard
// directories would then be read from the wrong place.
func spelledGlob(pattern string, check func(string) error) ([]string, error) {
	return spelledGlobDepth(pattern, 0, check)
}

// relativizeGlobMatches keeps relative pattern results relative to the
// virtual cwd. Exact matches can preserve meaningful symlink/../ spelling;
// if a host path does not share that spelling, fall back to lexical Rel.
func relativizeGlobMatches(env intbind.Env, matches []string) {
	for i, p := range matches {
		if rel, ok := pathspelling.Rel(env.Cwd(), p); ok {
			matches[i] = rel
			continue
		}
		if rel, err := filepath.Rel(env.Cwd(), p); err == nil {
			matches[i] = rel
		}
	}
}

func cleanGlobDir(dir string) string {
	if dir == "" {
		return "."
	}
	volume := filepath.VolumeName(dir)
	rest := dir[len(volume):]
	if rest != "" && allPathSeparators(rest) {
		return dir
	}
	for len(dir) > len(volume) && os.IsPathSeparator(dir[len(dir)-1]) {
		dir = dir[:len(dir)-1]
	}
	if dir == "" {
		return "."
	}
	return dir
}

func allPathSeparators(s string) bool {
	for i := 0; i < len(s); i++ {
		if !os.IsPathSeparator(s[i]) {
			return false
		}
	}
	return true
}

func spelledGlobDepth(pattern string, depth int, check func(string) error) ([]string, error) {
	const pathSeparatorsLimit = 10000
	if depth == pathSeparatorsLimit {
		return nil, filepath.ErrBadPattern
	}
	if _, err := filepath.Match(pattern, ""); err != nil {
		return nil, err
	}
	if !globHasMeta(pattern) {
		if _, err := os.Lstat(pattern); err != nil {
			return nil, nil
		}
		return []string{pattern}, nil
	}

	dir, file := filepath.Split(pattern)
	dir = cleanGlobDir(dir)
	volumeLen := len(filepath.VolumeName(dir))
	if !globHasMeta(dir[volumeLen:]) {
		return globDir(check, dir, file, nil)
	}
	if dir == pattern {
		return nil, filepath.ErrBadPattern
	}
	dirs, err := spelledGlobDepth(dir, depth+1, check)
	if err != nil {
		return nil, err
	}
	var matches []string
	for _, dir := range dirs {
		matches, err = globDir(check, dir, file, matches)
		if err != nil {
			return nil, err
		}
	}
	return matches, nil
}

func globDir(check func(string) error, dir, pattern string, matches []string) ([]string, error) {
	// Wildcards can expand to outbound links even when no file matches.
	if err := check(dir); err != nil {
		return nil, err
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return matches, nil
	}
	d, err := os.Open(dir)
	if err != nil {
		return matches, nil
	}
	defer d.Close()

	names, _ := d.Readdirnames(-1)
	sort.Strings(names)
	for _, name := range names {
		matched, err := filepath.Match(pattern, name)
		if err != nil {
			return matches, err
		}
		if matched {
			matches = append(matches, joinGlob(dir, name))
		}
	}
	return matches, nil
}

func joinGlob(dir, name string) string {
	return pathspelling.CleanDotSegments(pathspelling.Join(dir, name))
}

func globHasMeta(path string) bool {
	magic := `*?[`
	if stdruntime.GOOS != "windows" {
		magic = `*?[\`
	}
	return strings.ContainsAny(path, magic)
}
