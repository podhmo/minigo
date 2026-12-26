// Package navigate answers questions about declarations by name, from
// syntax alone: the outline of a file, the source of a symbol, its doc,
// and the symbols a module declares. It never runs, compiles or
// type-checks code, so it also reads packages that do not build.
//
// Whatever it could not read is reported in [Navigator.Notes] rather
// than left out silently.
package navigate

import (
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/scanner"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/podhmo/minigo/internal/inputlog"
	"github.com/podhmo/minigo/pkg/locator"
	"github.com/podhmo/minigo/resolve"
	"github.com/podhmo/minigo/syntax"
)

// Navigator looks up declarations from one directory. It caches what it
// parsed, so create a new one after the files changed. It is not safe for
// concurrent use.
type Navigator struct {
	// Bound returns the names minigo binds for an import path; ok is false
	// for a package it interprets from source. Nil leaves bindings out.
	Bound func(path string) (names []string, ok bool)

	cwd     string
	cfg     resolve.BuildConfig
	ctx     build.Context
	loc     *locator.Locator
	fset    *token.FileSet
	dirs    map[string][]*pkg
	noTests map[string]bool // the dirs read without their test files
	module  []*pkg          // the module's packages, once scanned
	notes   []string
	impls   map[[2]ast.Node]implResult // see implements
	// excluded are the files build constraints leave out, over all of dirs.
	excluded []string
	// following is set while types are traced into packages nobody asked
	// about; what those leave out is not worth a note.
	following bool
}

// pkg is the files of one directory that share a package: the package
// with its in-package tests, or its external test package.
type pkg struct {
	path  string // import path; an external test package ends in "_test"
	name  string
	dir   string
	files []*file
	decls []*Decl // see all
	top   map[string]*Decl
	owned map[string]map[string]*Decl // type -> method, see index
}

type file struct {
	name string // absolute
	test bool
	src  []byte
	ast  *ast.File

	pkg     *pkg
	scopes  *syntax.LocalScopes
	imports map[string]string // name -> import path, see importOf
}

// New returns a Navigator that resolves import paths and relative
// directories from dir. Files are selected by the build constraints of
// cfg.
func New(dir string, cfg resolve.BuildConfig) (*Navigator, error) {
	cwd, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := checkGoMod(cwd, cfg); err != nil {
		return nil, err
	}
	loc, err := locator.New(cwd, locator.WithGoModuleResolver())
	if err != nil {
		return nil, err
	}
	return &Navigator{
		cwd:  cwd,
		cfg:  cfg,
		ctx:  cfg.Context(),
		loc:  loc,
		fset: token.NewFileSet(),
		dirs: map[string][]*pkg{}, noTests: map[string]bool{},
	}, nil
}

// Notes lists what the answers so far leave out: files that do not parse
// completely, and files the build constraints exclude.
func (n *Navigator) Notes() []string {
	notes := slices.Clone(n.notes)
	if len(n.excluded) > 0 {
		const most = 5
		names, more := n.excluded, ""
		if len(names) > most {
			names, more = names[:most], fmt.Sprintf(" and %d more", len(names)-most)
		}
		notes = append(notes, fmt.Sprintf("%d file(s) not read because of build constraints: %s%s", len(n.excluded), strings.Join(names, ", "), more))
	}
	return notes
}

func (n *Navigator) notef(format string, args ...any) {
	n.notes = append(n.notes, fmt.Sprintf(format, args...))
}

// checkGoMod reports an error when the go.mod that governs dir is outside
// the allowed roots, which it may be even if dir is inside. It does not
// open the file.
func checkGoMod(dir string, cfg resolve.BuildConfig) error {
	for ; ; dir = filepath.Dir(dir) {
		name := filepath.Join(dir, "go.mod")
		if _, err := os.Lstat(name); err == nil {
			return cfg.CheckPath(name)
		}
		if dir == filepath.Dir(dir) {
			return nil
		}
	}
}

// importPath names dir after the module that owns it, or "" outside any
// module.
func importPath(dir string, cfg resolve.BuildConfig) string {
	if checkGoMod(dir, cfg) != nil {
		return ""
	}
	loc, err := locator.New(dir, locator.WithGoModuleResolver())
	if err != nil {
		return ""
	}
	path, err := loc.PathToImport(dir)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(path, "std/") // GOROOT/src is module std
}

// load reads the packages of dir: the package itself first, then its
// external tests. path overrides the import path derived from go.mod. A
// directory without Go files yields nothing. While types are followed, the
// test files of a dependency are not read.
func (n *Navigator) load(dir, path string) ([]*pkg, error) {
	noTests := n.following && !n.inModule(dir)
	if ps, ok := n.dirs[dir]; ok && (noTests || !n.noTests[dir]) {
		return ps, nil
	}
	if err := n.reads(dir); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	if path == "" {
		if path = importPath(dir, n.cfg); path == "" {
			path = filepath.ToSlash(dir)
		}
	}
	main := &pkg{path: path, dir: dir}
	xtest := &pkg{path: path + "_test", dir: dir}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || name[0] == '_' || name[0] == '.' {
			continue
		}
		if noTests && strings.HasSuffix(name, "_test.go") {
			continue
		}
		// MatchFile reads the file, also one it then excludes.
		if err := n.reads(filepath.Join(dir, name)); err != nil {
			return nil, err
		}
		// A file MatchFile cannot judge is broken near its package clause:
		// read it, and let parse report what is wrong.
		if ok, err := n.ctx.MatchFile(dir, name); err == nil && !ok {
			if n.following {
				continue
			}
			n.excluded = append(n.excluded, n.rel(filepath.Join(dir, name)))
			continue
		}
		f, err := n.parse(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		if f == nil {
			continue
		}
		p := main
		if f.test && strings.HasSuffix(f.ast.Name.Name, "_test") {
			p = xtest
		}
		if p.name == "" || (!f.test && p.files[0].test) {
			p.name = f.ast.Name.Name
		}
		f.pkg = p
		p.files = append(p.files, f)
	}
	var ps []*pkg
	for _, p := range []*pkg{main, xtest} {
		if len(p.files) > 0 {
			ps = append(ps, p)
		}
	}
	n.dirs[dir], n.noTests[dir] = ps, noTests
	return ps, nil
}

// reads is called before path is read: it refuses what the configuration
// does not allow, and logs what may change between two runs of a script.
func (n *Navigator) reads(path string) error {
	if err := n.cfg.CheckPath(path); err != nil {
		return err
	}
	if rel, err := filepath.Rel(n.ctx.GOROOT, path); err != nil || !filepath.IsLocal(rel) {
		inputlog.Path(path)
	}
	return nil
}

// parse reads one file, keeping the declarations the parser recovered
// from a file with syntax errors. It returns nil when nothing is usable.
func (n *Navigator) parse(name string) (*file, error) {
	src, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	f, err := parser.ParseFile(n.fset, name, src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil && !n.following {
		msg := err.Error()
		if list := (scanner.ErrorList)(nil); errors.As(err, &list) && len(list) > 0 {
			msg = fmt.Sprintf("line %d: %s", list[0].Pos.Line, list[0].Msg)
		}
		n.notef("%s: syntax error, declarations may be missing: %s", n.rel(name), msg)
	}
	if f == nil || f.Name == nil || f.Name.Name == "" {
		return nil, nil
	}
	return &file{name: name, test: strings.HasSuffix(name, "_test.go"), src: src, ast: f}, nil
}

// modulePackages loads every package of the module that owns the
// Navigator's directory. Nested modules are not part of it.
func (n *Navigator) modulePackages() ([]*pkg, error) {
	if n.module != nil {
		return n.module, nil
	}
	root := n.loc.RootDir()
	inputlog.Tree(root)
	repo, err := resolve.ScanRepo(root)
	if err != nil {
		return nil, err
	}
	own, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	var module []*pkg
	nested := map[string]bool{}
	for _, rp := range repo {
		if rp.ModuleDir != "" && rp.ModuleDir != own {
			nested[rp.ModuleDir] = true
			continue
		}
		rel, err := filepath.Rel(own, rp.Dir)
		if err != nil {
			return nil, err
		}
		// Spell the directory from root, so a package reached by import
		// path and by this scan is one package.
		ps, err := n.load(filepath.Join(root, rel), modulePath(rp))
		if err != nil {
			return nil, err
		}
		module = append(module, ps...)
	}
	if len(nested) > 0 {
		n.notef("%d nested module(s) not searched; run minigo inside one to search it", len(nested))
	}
	n.module = module // only once complete: an error must not hide later
	return n.module, nil
}

// modulePath is the import path of a scanned package, or "" when no
// module names it.
func modulePath(rp *resolve.RepoPackage) string {
	if rp.ModuleDir == "" {
		return ""
	}
	return rp.ImportPath
}

// inModule reports whether dir is under the Navigator's module.
func (n *Navigator) inModule(dir string) bool {
	rel, err := filepath.Rel(n.loc.RootDir(), dir)
	return err == nil && filepath.IsLocal(rel)
}

// rel spells a path relative to the Navigator's directory when it is
// inside it, and always with forward slashes.
func (n *Navigator) rel(name string) string {
	if r, err := filepath.Rel(n.cwd, name); err == nil && filepath.IsLocal(r) {
		return filepath.ToSlash(r)
	}
	return filepath.ToSlash(name)
}
