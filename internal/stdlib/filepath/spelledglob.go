package filepath

import (
	"os"
	"path/filepath"
	stdruntime "runtime"
	"sort"
	"strings"

	"github.com/podhmo/minigo/internal/pathspelling"
)

// spelledGlob is filepath.Glob except that directory traversal keeps the
// caller's spelling. filepath.Join inside the host glob cleans dot-dot
// before the kernel has resolved earlier symlinks; recursive wildcard
// directories would then be read from the wrong place.
func spelledGlob(pattern string) ([]string, error) {
	return spelledGlobDepth(pattern, 0)
}

func spelledGlobDepth(pattern string, depth int) ([]string, error) {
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
		return globDir(dir, file, nil)
	}
	if dir == pattern {
		return nil, filepath.ErrBadPattern
	}
	dirs, err := spelledGlobDepth(dir, depth+1)
	if err != nil {
		return nil, err
	}
	var matches []string
	for _, dir := range dirs {
		matches, err = globDir(dir, file, matches)
		if err != nil {
			return nil, err
		}
	}
	return matches, nil
}

func globDir(dir, pattern string, matches []string) ([]string, error) {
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
			matches = append(matches, pathspelling.Join(dir, name))
		}
	}
	return matches, nil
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

func globHasMeta(path string) bool {
	magic := `*?[`
	if stdruntime.GOOS != "windows" {
		magic = `*?[\`
	}
	return strings.ContainsAny(path, magic)
}
