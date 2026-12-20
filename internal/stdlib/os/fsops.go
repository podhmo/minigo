package stdos

import (
	intbind "github.com/podhmo/minigo/internal/bind"
	"github.com/podhmo/minigo/internal/stdlib"
)

// fsOp2 applies a one-path os operation after resolving the script path
// through the virtual cwd + AllowedRoots check; the result goes back as a
// Go-style (value, err) tuple.
func fsOp2[T any](env intbind.Env, resolve func(intbind.Env, string) (string, error), a []any, op func(string) (T, error)) (any, error) {
	sp := stdlib.Str(a[0])
	p, err := resolve(env, sp)
	if err != nil {
		return nil, err
	}
	v, err := op(p)
	return stdlib.RetErr2(v, stdlib.ScriptPathErr(err, sp, p))
}

func removeOp(env intbind.Env, a []any, op func(string) error) (any, error) {
	sp := stdlib.Str(a[0])
	p, err := entryPath(env, sp)
	if err != nil {
		return nil, err
	}
	return stdlib.ErrVal(stdlib.ScriptPathErr(op(p), sp, p)), nil
}
