package resolve

import (
	"path/filepath"
	"strings"
)

// resolveSymlinkNearest absolutizes path and resolves symlinks as far as
// the filesystem allows: the path itself when it exists, otherwise the
// longest existing ancestor is resolved and the remaining tail re-joined.
func resolveSymlinkNearest(path string) (string, error) {
	abs := path
	if !filepath.IsAbs(abs) {
		var err error
		abs, err = filepath.Abs(path)
		if err != nil {
			return "", err
		}
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved, nil
	}
	var tail []string
	dir := abs
	for {
		parent := parentSpelling(dir)
		if parent == dir {
			return abs, nil // reached the filesystem root unresolved
		}
		tail = append([]string{filepath.Base(dir)}, tail...)
		dir = parent
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			parts := append([]string{resolved}, tail...)
			return filepath.Join(parts...), nil
		}
	}
}

// parentSpelling strips the final path element without cleaning earlier
// dot-dot elements. filepath.Dir would collapse "link/.." before the
// kernel or EvalSymlinks can resolve "link", misclassifying paths whose
// symlink target leaves the original parent hierarchy.
func parentSpelling(path string) string {
	trimmed := strings.TrimRight(path, string(filepath.Separator))
	if trimmed == "" {
		return string(filepath.Separator)
	}
	i := strings.LastIndex(trimmed, string(filepath.Separator))
	if i < 0 {
		return "."
	}
	if i == 0 {
		return string(filepath.Separator)
	}
	return trimmed[:i]
}
