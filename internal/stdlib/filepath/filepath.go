package filepath

import (
	"go/constant"
	"os"
	"path/filepath"

	intbind "github.com/podhmo/minigo/internal/bind"
	"github.com/podhmo/minigo/internal/pathspelling"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

func Install(bind stdlib.Bind, h stdlib.Helpers, env intbind.Env) {
	// path/filepath: pure path math is always available (generated);
	// operations that touch the filesystem (Glob, WalkDir, Walk,
	// EvalSymlinks) go through env.FsPath like the os.* equivalents.
	tbl := pathFilepathGenEntries()
	tbl["Separator"] = &runtime.UConst{V: constant.MakeInt64(os.PathSeparator), Rune: true}
	tbl["ListSeparator"] = &runtime.UConst{V: constant.MakeInt64(os.PathListSeparator), Rune: true}
	// Abs/Rel anchor relative paths at the engine's virtual cwd, not the
	// host process's (divergence from real filepath.Abs is deliberate).
	tbl["Abs"] = h.Fn1("filepath.Abs", func(a []any) (any, error) { return stdlib.RetErr2(env.CwdAbs(stdlib.Str(a[0])), nil) })
	tbl["Rel"] = h.Fn2("filepath.Rel", func(a []any) (any, error) {
		return stdlib.RetErr2(filepath.Rel(env.CwdAbs(stdlib.Str(a[0])), env.CwdAbs(stdlib.Str(a[1]))))
	}, filepath.Rel)
	tbl["EvalSymlinks"] = h.Fn1("filepath.EvalSymlinks", func(a []any) (any, error) {
		sp := stdlib.Str(a[0])
		p, err := env.FsPath(sp)
		if err != nil {
			return nil, err
		}
		r, err := filepath.EvalSymlinks(p)
		return stdlib.RetErr2(r, stdlib.ScriptPathErr(err, sp, p))
	}, filepath.EvalSymlinks)
	tbl["Glob"] = h.Fn1("filepath.Glob", func(a []any) (any, error) {
		pat := stdlib.Str(a[0])
		ap, err := env.FsPath(pat)
		if err != nil {
			return nil, err
		}
		m, err := filepath.Glob(ap)
		if err != nil {
			return stdlib.RetErr2([]string(nil), err)
		}
		// A pattern inside the roots can still expand through an in-root
		// symlink into files outside them; matches are re-checked and an
		// escape comes back as the call's error value (Go's shape), not
		// a trap — the script gets nil matches either way.
		for _, p := range m {
			if err := env.CheckPath(p); err != nil {
				return stdlib.RetErr2([]string(nil), err)
			}
		}
		if !filepath.IsAbs(pat) {
			// Go returns matches in the shape of the pattern: keep
			// relative patterns relative to the virtual cwd.
			for i, p := range m {
				if rel, ok := pathspelling.Rel(env.Cwd(), p); ok {
					m[i] = rel
				}
			}
		}
		return stdlib.RetErr2(m, nil)
	}, filepath.Glob)
	installWalk(tbl, env)
	bind("path/filepath", tbl)
}
