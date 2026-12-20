package resolve

import (
	"os"
	"path/filepath"
	"syscall"

	"github.com/podhmo/minigo/internal/pathspelling"
)

// Resolve the nearest existing ancestor, keeping unresolved ".." in order.
func resolveSymlinkNearest(path string) (string, error) {
	abs := path
	if !filepath.IsAbs(abs) {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		abs = pathspelling.Join(cwd, path)
	}
	var tail []string
	for links := 0; links <= 255; {
		resolved, err := filepath.EvalSymlinks(abs)
		if err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = pathspelling.Join(resolved, tail[i])
			}
			return resolved, nil
		}
		parent := pathspelling.Parent(abs)
		if parent == abs {
			return "", err
		}
		// O_CREATE follows even a dangling link. Check its destination
		// before treating the missing suffix as a new file.
		if target, readErr := os.Readlink(abs); readErr == nil {
			links++
			if !filepath.IsAbs(target) {
				target = pathspelling.Join(parent, target)
			}
			abs = target
			continue
		}
		if part := filepath.Base(abs); part != "." {
			tail = append(tail, part)
		}
		abs = parent
	}
	return "", &os.PathError{Op: "evalsymlinks", Path: path, Err: syscall.ELOOP}
}
