package filepath

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	intbind "github.com/podhmo/minigo/internal/bind"
	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/pathspelling"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

func installWalk(tbl map[string]runtime.Value, env intbind.Env) {
	tbl["WalkDir"] = &runtime.BuiltinFunc{Name: "filepath.WalkDir", SyncCallbacks: true, Fn: func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("filepath.WalkDir needs 2 args, got %d", len(args))
		}
		root := stdlib.Str(hostbridge.GoNative(args[0]))
		cb := args[1]
		ap, err := env.FsPath(root)
		if err != nil {
			return nil, err
		}
		werr := filepath.WalkDir(ap, func(p string, d fs.DirEntry, werr error) error {
			var dv runtime.Value = runtime.NIL
			if d != nil {
				if p == ap {
					d = walkRootEntry(d, hostSpelling(env, root))
				}
				dv = &runtime.GoValue{V: d}
			}
			return walkCallback(v, env, cb, root, ap, p, dv, werr)
		})
		return stdlib.ErrVal(werr), nil
	}}
	tbl["Walk"] = &runtime.BuiltinFunc{Name: "filepath.Walk", SyncCallbacks: true, Fn: func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("filepath.Walk needs 2 args, got %d", len(args))
		}
		root := stdlib.Str(hostbridge.GoNative(args[0]))
		cb := args[1]
		ap, err := env.FsPath(root)
		if err != nil {
			return nil, err
		}
		werr := filepath.Walk(ap, func(p string, info fs.FileInfo, werr error) error {
			var iv runtime.Value = runtime.NIL
			if info != nil {
				if p == ap {
					info = walkRootInfo(info, hostSpelling(env, root))
				}
				iv = &runtime.GoValue{V: info}
			}
			return walkCallback(v, env, cb, root, ap, p, iv, werr)
		})
		return stdlib.ErrVal(werr), nil
	}}
}

// hostSpelling anchors a script path at the virtual cwd WITHOUT
// cleaning it, so a host lstat names the result like gc's lstat of the
// spelled path (basename "." for ".", ".." for "a/b/..").
func hostSpelling(env intbind.Env, p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return env.Cwd() + string(filepath.Separator) + p
}

// walkRootEntry/walkRootInfo give the walk root gc's entry: gc lstats
// the root as written, so its Name() is the base of the script's
// spelling — the host walked the resolved absolute path, whose base is
// the directory's own name. Re-lstatting the uncleaned host spelling
// yields the same host types gc hands over (fs.FileInfoToDirEntry's
// entry, *os.fileStat); on failure the host's own entry stands.
func walkRootEntry(d fs.DirEntry, hp string) fs.DirEntry {
	if filepath.Base(hp) == d.Name() {
		return d
	}
	if fi, err := os.Lstat(hp); err == nil {
		return fs.FileInfoToDirEntry(fi)
	}
	return d
}

func walkRootInfo(fi fs.FileInfo, hp string) fs.FileInfo {
	if filepath.Base(hp) == fi.Name() {
		return fi
	}
	if li, err := os.Lstat(hp); err == nil {
		return li
	}
	return fi
}

// walkScriptPath maps host path p back onto the script's root spelling:
// gc hands the root over verbatim ("./a", "a/") and joins descendants
// onto it.
func walkScriptPath(root, ap, p string) string {
	if p == ap {
		return root
	}
	// filepath.Walk joins descendants with filepath.Join even when the
	// root spelling contains dot or dot-dot segments.
	if rel, err := filepath.Rel(filepath.Clean(ap), p); err == nil && filepath.IsLocal(rel) {
		return filepath.Join(root, rel)
	}
	return stdlib.ScriptPathOf(root, ap, p)
}

func walkScriptPathErr(err error, root, ap string) error {
	if pe, ok := err.(*fs.PathError); ok {
		pe.Path = walkScriptPath(root, ap, pe.Path)
		return err
	}
	return stdlib.ScriptPathErr(err, root, ap)
}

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

// walkCallback passes script-shaped paths and errors through the host
// walk callback, preserving fs.SkipDir/SkipAll and script error identity.
func walkCallback(v runtime.MemberCaller, env intbind.Env, cb runtime.Value, root, ap, p string, entry runtime.Value, werr error) error {
	if err := walkCheckPath(env, p, entry); err != nil {
		return err
	}
	sp := walkScriptPath(root, ap, p)
	r := hostbridge.CallOrPanic(v, cb, []runtime.Value{sp, entry, stdlib.ErrVal(walkScriptPathErr(werr, root, ap))})
	return hostbridge.HostErrOf(v, r)
}
