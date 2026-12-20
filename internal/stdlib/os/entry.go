package stdos

import (
	"os"
	"path/filepath"

	intbind "github.com/podhmo/minigo/internal/bind"
	"github.com/podhmo/minigo/internal/pathspelling"
)

// entryPath authorizes operations on the last directory entry itself.
// Follow links in the parent, preserving the order of links and "..".
func entryPath(env intbind.Env, sp string) (string, error) {
	if sp == "" || len(env.AllowedRoots()) == 0 {
		return env.FsPath(sp)
	}
	p := sp
	if !filepath.IsAbs(p) {
		p = pathspelling.Join(env.Cwd(), p)
	}
	// A trailing separator requires directory resolution. RemoveAll can
	// also strip it and unlink the entry, so require both checks.
	trimmed := pathspelling.TrimTrailingSeparators(p)
	if trimmed != p {
		if err := env.CheckPath(p); err != nil {
			return "", err
		}
	}
	if base := filepath.Base(p); base == "." || base == ".." {
		return env.FsPath(sp)
	}
	if err := env.CheckPath(pathspelling.Parent(p)); err != nil {
		// An allowed root itself may have an unauthorized parent.
		// Only a non-link can be authorized by its own resolved path.
		if env.CheckPath(p) == nil {
			if info, statErr := os.Lstat(trimmed); statErr == nil && info.Mode()&os.ModeSymlink == 0 {
				return p, nil
			}
		}
		return "", err
	}
	return p, nil
}
