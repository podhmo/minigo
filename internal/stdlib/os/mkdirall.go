package stdos

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	intbind "github.com/podhmo/minigo/internal/bind"
	"github.com/podhmo/minigo/internal/pathspelling"
)

// mkdirAllChecked is os.MkdirAll under the restricted filesystem policy.
// Checking only the final spelling is not enough: recursive creation can
// make a missing component real and thereby change how a later dot-dot or
// symlink resolves. Create componentwise, checking each prefix only after
// earlier prefixes exist so the policy sees the same path the kernel sees.
func mkdirAllChecked(env intbind.Env, path string, perm fs.FileMode) error {
	if path == "" {
		return os.MkdirAll(path, perm)
	}
	inside := false
	for _, prefix := range spelledPrefixes(path) {
		check := env.CheckPath(prefix)
		if check == nil {
			inside = true
		} else if inside {
			return check
		}

		st, err := os.Stat(prefix)
		if err == nil {
			if st.IsDir() {
				continue
			}
			return &fs.PathError{Op: "mkdir", Path: prefix, Err: errNotDir}
		}
		if !os.IsNotExist(err) {
			return err
		}
		if check != nil {
			return check
		}
		if err := os.Mkdir(prefix, perm); err != nil {
			if !os.IsExist(err) {
				return err
			}
			st, statErr := os.Stat(prefix)
			if statErr != nil || !st.IsDir() {
				return err
			}
		}
	}
	return nil
}

var errNotDir = syscall.ENOTDIR

func spelledPrefixes(path string) []string {
	end := strings.TrimRightFunc(path, func(r rune) bool {
		return r <= 255 && os.IsPathSeparator(byte(r))
	})
	if end == "" {
		end = string(filepath.Separator)
	}
	var reversed []string
	for {
		reversed = append(reversed, end)
		parent := pathspelling.Parent(end)
		if parent == end {
			break
		}
		end = parent
	}
	prefixes := make([]string, len(reversed))
	for i := range reversed {
		prefixes[len(reversed)-1-i] = reversed[i]
	}
	return prefixes
}
