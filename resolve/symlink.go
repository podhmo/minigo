package resolve

import (
	"path/filepath"

	"github.com/podhmo/minigo/internal/pathspelling"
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
		parent := pathspelling.Parent(dir)
		if parent == dir {
			return abs, nil // reached the filesystem root unresolved
		}
		tail = append([]string{filepath.Base(dir)}, tail...)
		dir = parent
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			// The tail did not exist when it was checked; cleaning a
			// dot-dot out of it would miss paths MkdirAll later creates.
			for _, part := range tail {
				resolved = pathspelling.Join(resolved, part)
			}
			return resolved, nil
		}
	}
}
