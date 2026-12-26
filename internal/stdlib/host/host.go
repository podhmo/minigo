package host

import (
	"errors"
	"os"

	intbind "github.com/podhmo/minigo/internal/bind"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

func Install(bind stdlib.Bind, h stdlib.Helpers, env intbind.Env) {
	// host: the gopls-friendly stub-package surface (plan §11). Scripts
	// import the real module path ("github.com/podhmo/minigo/host", which
	// ships panic("minigo intrinsic") bodies); it resolves to this
	// intrinsic table, so stub bodies never execute.
	hostpkg := map[string]runtime.Value{
		"Exit": h.Fn("host.Exit", func(a []any) (any, error) {
			return nil, errors.New("host.Exit is not supported: an interpreted program cannot terminate the host process")
		}),
	}

	if len(env.AllowedRoots()) == 0 {
		hostpkg["Getenv"] = h.Fn("host.Getenv", func(a []any) (any, error) { return stdlib.Getenv(stdlib.Str(a[0])), nil }, stdlib.Getenv)
		hostpkg["Environ"] = h.Fn("host.Environ", func(a []any) (any, error) { return stdlib.StrsSlice(stdlib.Environ()), nil }, stdlib.Environ)
		hostpkg["Args"] = h.Fn("host.Args", func(a []any) (any, error) { return stdlib.StrsSlice(os.Args), nil })
		hostpkg["Hostname"] = h.Fn("host.Hostname", func(a []any) (any, error) {
			return stdlib.RetErr2(os.Hostname())
		}, os.Hostname)
		hostpkg["Getwd"] = h.Fn("host.Getwd", func(a []any) (any, error) {
			return stdlib.RetErr2(os.Getwd())
		}, os.Getwd)
	}

	bind("github.com/podhmo/minigo/host", hostpkg)
}
