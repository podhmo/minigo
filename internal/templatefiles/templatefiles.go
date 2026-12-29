// Package templatefiles makes the functions of text/template and
// html/template that read files follow the file policy of the engine: names
// are relative to its working directory and must be in its allowed roots.
package templatefiles

import (
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"path/filepath"
	"reflect"
	texttemplate "text/template"

	"github.com/podhmo/minigo/internal/inputlog"
)

// Paths is the file policy of an engine.
type Paths interface {
	// FsPath maps a path the script spells to one of the host, and fails
	// when the policy denies it.
	FsPath(p string) (string, error)
	// CheckPath fails when the policy denies the host path p.
	CheckPath(p string) error
}

// Caller is a VM that knows the policy of its engine.
type Caller interface{ FilePaths() Paths }

// Of returns the policy of the engine that vc, a VM, belongs to. A caller
// that has none may read no file.
func Of(vc any) Paths {
	if c, ok := vc.(Caller); ok {
		if p := c.FilePaths(); p != nil {
			return p
		}
	}
	return denied{}
}

type denied struct{}

func (denied) FsPath(p string) (string, error) { return "", denied{}.CheckPath(p) }
func (denied) CheckPath(p string) error {
	return &fs.PathError{Op: "open", Path: p, Err: fs.ErrPermission}
}

// Files is ParseFiles, a function or a method value, under the policy p.
func Files[T any](p Paths, parse func(...string) (T, error)) func(...string) (T, error) {
	return func(names ...string) (T, error) {
		var zero T
		inputlog.Unknown("ParseFiles")
		spelled := map[string]string{}
		paths := make([]string, len(names))
		for i, name := range names {
			path, err := p.FsPath(name)
			if err != nil {
				return zero, err
			}
			paths[i], spelled[path] = path, name
		}
		t, err := parse(paths...)
		var pe *fs.PathError
		if errors.As(err, &pe) {
			if name, ok := spelled[pe.Path]; ok {
				pe.Path = name
			}
		}
		return t, err
	}
}

// Glob is the ParseGlob that belongs to the ParseFiles parse, of package pkg,
// under the policy p.
func Glob[T any](p Paths, pkg string, parse func(...string) (T, error)) func(string) (T, error) {
	return func(pattern string) (T, error) {
		var zero T
		inputlog.Unknown("ParseGlob")
		path, err := p.FsPath(pattern)
		if err != nil {
			return zero, err
		}
		names, err := filepath.Glob(path)
		if err != nil {
			return zero, err
		}
		if len(names) == 0 {
			return zero, fmt.Errorf("%s: pattern matches no files: %#q", pkg, pattern)
		}
		for _, name := range names {
			// a link in an allowed directory can lead out of it
			if err := p.CheckPath(name); err != nil {
				return zero, err
			}
		}
		return parse(names...)
	}
}

// Method returns the method name of recv, a value of the host, under the
// policy of vc. It is not valid when the method does not read files: any
// other method needs no policy.
func Method(recv reflect.Value, name string, vc any) reflect.Value {
	if name != "ParseFiles" && name != "ParseGlob" || !recv.IsValid() || !recv.CanInterface() {
		return reflect.Value{}
	}
	switch t := recv.Interface().(type) {
	case *texttemplate.Template:
		return method(vc, name, "template", t.ParseFiles)
	case *template.Template:
		return method(vc, name, "html/template", t.ParseFiles)
	}
	return reflect.Value{}
}

func method[T any](vc any, name, pkg string, parse func(...string) (T, error)) reflect.Value {
	if name == "ParseGlob" {
		return reflect.ValueOf(Glob(Of(vc), pkg, parse))
	}
	return reflect.ValueOf(Files(Of(vc), parse))
}
