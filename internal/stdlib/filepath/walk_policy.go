package filepath

import (
	"io/fs"

	intbind "github.com/podhmo/minigo/internal/bind"
	"github.com/podhmo/minigo/internal/pathspelling"
	"github.com/podhmo/minigo/internal/runtime"
)

// walkCheckPath authorizes the path Walk actually reads. Child symlinks
// are not followed by Walk/WalkDir, so their target stays unread and only
// the containing directory needs authorization.
func walkCheckPath(env intbind.Env, p string, entry runtime.Value) error {
	if walkEntrySymlink(entry) {
		return env.CheckPath(pathspelling.Parent(p))
	}
	return env.CheckPath(p)
}

func walkEntrySymlink(entry runtime.Value) bool {
	gv, ok := entry.(*runtime.GoValue)
	if !ok {
		return false
	}
	if d, ok := gv.V.(fs.DirEntry); ok {
		return d.Type()&fs.ModeSymlink != 0
	}
	if info, ok := gv.V.(fs.FileInfo); ok {
		return info.Mode()&fs.ModeSymlink != 0
	}
	return false
}
