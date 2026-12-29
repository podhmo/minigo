package stdos

import (
	"os"
	"path/filepath"
	"reflect"

	intbind "github.com/podhmo/minigo/internal/bind"
	"github.com/podhmo/minigo/internal/inputlog"
	"github.com/podhmo/minigo/internal/stdlib"
)

// scriptRoot is the *os.Root that OpenRoot returns: Name, and the Name of
// the files it opens, spell the directory as the script passed it. Its
// operations stay below the directory, which the allowed roots contain.
type scriptRoot struct {
	*os.Root
	name string
}

func (r *scriptRoot) Name() string          { return r.name }
func (r *scriptRoot) APIType() reflect.Type { return reflect.TypeFor[*os.Root]() }

// file wraps a file opened below r. The results of the methods are `any`,
// so that a failure gives the script a plain nil.
func (r *scriptRoot) file(f *os.File, err error, name string) (any, error) {
	if err != nil {
		return nil, err
	}
	return &scriptFile{File: f, name: filepath.Join(r.name, name)}, nil
}

func (r *scriptRoot) Open(name string) (any, error) {
	f, err := r.Root.Open(name)
	return r.file(f, err, name)
}

func (r *scriptRoot) Create(name string) (any, error) {
	f, err := r.Root.Create(name)
	return r.file(f, err, name)
}

func (r *scriptRoot) OpenFile(name string, flag int, perm os.FileMode) (any, error) {
	f, err := r.Root.OpenFile(name, flag, perm)
	return r.file(f, err, name)
}

func (r *scriptRoot) OpenRoot(name string) (any, error) {
	sub, err := r.Root.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	return &scriptRoot{Root: sub, name: filepath.Join(r.name, name)}, nil
}

// openRoot is os.OpenRoot.
func openRoot(env intbind.Env, a []any) (any, error) {
	sp := stdlib.Str(a[0])
	p, err := env.FsPath(sp)
	if err != nil {
		return nil, err
	}
	r, err := os.OpenRoot(p)
	if err != nil {
		return stdlib.RetErr2[any](nil, stdlib.ScriptPathErr(err, sp, p))
	}
	inputlog.Tree(p) // its reads do not come back through env
	return stdlib.RetErr2(&scriptRoot{Root: r, name: sp}, nil)
}

// openInRoot is os.OpenInRoot.
func openInRoot(env intbind.Env, a []any) (any, error) {
	sp, name := stdlib.Str(a[0]), stdlib.Str(a[1])
	p, err := env.FsPath(sp)
	if err != nil {
		return nil, err
	}
	inputlog.Tree(p)
	f, err := os.OpenInRoot(p, name)
	if err != nil {
		return stdlib.RetErr2[any](nil, stdlib.ScriptPathErr(err, sp, p))
	}
	return stdlib.RetErr2(&scriptFile{File: f, name: filepath.Join(sp, name)}, nil)
}
