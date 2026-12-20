package filepath

import (
	"os"
	"path/filepath"
)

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
