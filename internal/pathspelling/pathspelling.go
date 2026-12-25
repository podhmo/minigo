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

func TrimTrailingSeparators(path string) string {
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
	trimmed := TrimTrailingSeparators(path)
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

// CleanDotSegments removes only dot segments and duplicate separators.
// Unlike filepath.Clean it never reorders or removes dot-dot segments, so
// a symlink before dot-dot still resolves in kernel order.
func CleanDotSegments(path string) string {
	volume := filepath.VolumeName(path)
	rest := path[len(volume):]
	rooted := rest != "" && os.IsPathSeparator(rest[0])
	parts := make([]string, 0, strings.Count(rest, string(filepath.Separator))+1)
	start := 0
	for i := 0; i <= len(rest); i++ {
		if i != len(rest) && !os.IsPathSeparator(rest[i]) {
			continue
		}
		part := rest[start:i]
		if part != "" && part != "." {
			parts = append(parts, part)
		}
		start = i + 1
	}

	var out strings.Builder
	out.WriteString(volume)
	if rooted {
		out.WriteByte(filepath.Separator)
	}
	for i, part := range parts {
		if i > 0 {
			out.WriteByte(filepath.Separator)
		}
		out.WriteString(part)
	}
	if out.Len() == 0 {
		return "."
	}
	return out.String()
}
