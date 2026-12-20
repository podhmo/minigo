package pathspelling

import (
	"os"
	"path/filepath"
	"strings"
)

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
