// Package pathspelling manipulates host path strings without lexical
// cleaning, so dot-dot elements remain ordered after symlinks as the
// kernel resolves them.
package pathspelling

import (
	"os"
	"path/filepath"
	"strings"
)

func isSeparatorByte(c byte) bool { return os.IsPathSeparator(c) }

func trimTrailingSeparators(path string) string {
	for len(path) != 0 && isSeparatorByte(path[len(path)-1]) {
		path = path[:len(path)-1]
	}
	return path
}

func lastSeparator(path string) int {
	for i := len(path) - 1; i >= 0; i-- {
		if isSeparatorByte(path[i]) {
			return i
		}
	}
	return -1
}

// Parent strips the final path element without cleaning earlier dot-dot
// elements. filepath.Dir would collapse "link/.." before the kernel or
// EvalSymlinks can resolve "link".
func Parent(path string) string {
	trimmed := trimTrailingSeparators(path)
	if trimmed == "" {
		if filepath.IsAbs(path) {
			return string(filepath.Separator)
		}
		return "."
	}
	volume := filepath.VolumeName(trimmed)
	if trimmed == volume {
		return trimmed
	}
	i := lastSeparator(trimmed)
	if i < 0 {
		return "."
	}
	if i == 0 {
		return string(filepath.Separator)
	}
	if volume != "" && i == len(volume) {
		return volume + string(filepath.Separator)
	}
	return trimmed[:i]
}

// Join appends name to dir without cleaning either side. Unlike
// filepath.Join, "a/../b" stays spelled in that order.
func Join(dir, name string) string {
	if dir == "" {
		return name
	}
	if isSeparatorByte(dir[len(dir)-1]) {
		return dir + name
	}
	return dir + string(filepath.Separator) + name
}

// Rel returns p below base as a spelled suffix, without cleaning either
// side. It is intended for paths known to share the same host prefix.
func Rel(base, p string) (string, bool) {
	if p == base {
		return ".", true
	}
	rest, ok := strings.CutPrefix(p, base)
	if !ok || rest == "" {
		return "", false
	}
	if isSeparatorByte(rest[0]) {
		return rest[1:], true
	}
	if base != "" && isSeparatorByte(base[len(base)-1]) {
		return rest, true
	}
	return "", false
}
