// Package navigate answers questions about declarations by name, from
// syntax alone: the outline of a file, the source of a symbol, its doc,
// and the symbols a module declares. It never runs, compiles or
// type-checks code, so it also reads packages that do not build.
//
// Whatever it could not read is reported in [Navigator.Notes] rather
// than left out silently.
package navigate

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/build/constraint"
	"go/parser"
	"go/scanner"
	"go/token"
	"io"
	"os"
	pathpkg "path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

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
	noTests map[string]bool       // the dirs read without their test files
	parsed  map[string]parsedFile // read but not yet part of a package
	names   map[string]string     // see packageName
	located map[string]string     // see dirOf
	scope   string                // the directory modulePackages scans
	path    string                // the import path of scope, see In
	scan    *moduleScan           // see parseModule
	module  []*pkg                // the packages in scope, once scanned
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
	rel  string // as shown, see Navigator.rel
	test bool
	src  []byte
	ast  *ast.File
	// blanked are the function bodies of src that ast leaves empty.
	blanked [][2]int

	pkg     *pkg
	scopes  map[ast.Decl]*syntax.LocalScopes // see localScopes
	imports map[string]string                // name -> import path, see importOf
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
		cwd:   cwd,
		cfg:   cfg,
		ctx:   cfg.Context(),
		loc:   loc,
		scope: loc.RootDir(),
		fset:  token.NewFileSet(),
		dirs:  map[string][]*pkg{}, noTests: map[string]bool{},
		parsed: map[string]parsedFile{}, names: map[string]string{}, located: map[string]string{},
	}, nil
}

// In narrows or moves the search from the module that owns the Navigator's
// directory to ref, a directory of that module or an import path, and the
// packages below it. Imports still resolve as in that module, so a
// dependency is searched together with the versions the module builds it
// with. Call it before asking anything.
func (n *Navigator) In(ref string) error {
	if !isDir(ref) {
		dir, err := n.loc.FindPackageDir(ref)
		if err != nil {
			return fmt.Errorf("package %s not found: %w", ref, err)
		}
		n.scope, n.path = dir, ref
		return nil
	}
	dir := n.abs(ref)
	if st, err := os.Stat(dir); err != nil {
		return err
	} else if !st.IsDir() {
		return fmt.Errorf("%s is not a directory", ref)
	}
	if goMod(dir) != goMod(n.cwd) {
		return fmt.Errorf("%s is outside the current module: name a dependency by its import path, or run minigo inside that directory", ref)
	}
	n.scope = dir
	return nil
}

// Notes lists what the answers so far leave out: files that do not parse
// completely, and files the build constraints exclude.
func (n *Navigator) Notes() []string {
	return Union{n}.Notes()
}

// excludedNote tells about the files that build constraints exclude.
func (n *Navigator) excludedNote(excluded []string) string {
	const most = 5
	names, more := slices.Clone(excluded), ""
	if len(names) > most {
		names, more = names[:most], fmt.Sprintf(" and %d more", len(names)-most)
	}
	for i, name := range names {
		if expr := buildExpr(n.abs(name)); expr != "" {
			names[i] += " (" + expr + ")"
		}
	}
	return fmt.Sprintf("%d file(s) not read because of build constraints: %s%s", len(excluded), strings.Join(names, ", "), more)
}

// buildExpr returns what the //go:build line of a file asks for, or "" when
// it has none or a long one: the name of the file is then what excludes it,
// or tells more.
func buildExpr(name string) string {
	f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.PackageClauseOnly|parser.ParseComments)
	if err != nil {
		return ""
	}
	for _, g := range f.Comments {
		for _, c := range g.List {
			if c.Pos() < f.Package && constraint.IsGoBuild(c.Text) {
				if x, err := constraint.Parse(c.Text); err == nil && len(x.String()) <= 60 {
					return x.String()
				}
			}
		}
	}
	return ""
}

func (n *Navigator) notef(format string, args ...any) {
	n.notes = append(n.notes, fmt.Sprintf(format, args...))
}

// checkGoMod reports an error when the go.mod that governs dir is outside
// the allowed roots, which it may be even if dir is inside. It does not
// open the file.
func checkGoMod(dir string, cfg resolve.BuildConfig) error {
	if name := goMod(dir); name != "" {
		return cfg.CheckPath(name)
	}
	return nil
}

// goMod returns the go.mod that governs dir, or "" outside any module.
func goMod(dir string) string {
	for ; ; dir = filepath.Dir(dir) {
		name := filepath.Join(dir, "go.mod")
		if _, err := os.Lstat(name); err == nil {
			return name
		}
		if dir == filepath.Dir(dir) {
			return ""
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
	names, err := goFiles(dir, noTests)
	if err != nil {
		return nil, err
	}
	n.parse(names)
	if path == "" {
		if path = importPath(dir, n.cfg); path == "" {
			path = filepath.ToSlash(dir)
		}
	}
	main := &pkg{path: path, dir: dir}
	xtest := &pkg{path: path + "_test", dir: dir}
	for _, name := range names {
		got := n.parsed[name]
		delete(n.parsed, name)
		if got.err != nil {
			return nil, got.err
		}
		if !n.following {
			if got.excluded {
				n.excluded = append(n.excluded, n.rel(name))
			}
			n.noteSyntax(name, got)
		}
		f := got.file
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

// goFiles lists the files of dir that the go tool would consider.
func goFiles(dir string, noTests bool) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || name[0] == '_' || name[0] == '.' {
			continue
		}
		if noTests && strings.HasSuffix(name, "_test.go") {
			continue
		}
		out = append(out, filepath.Join(dir, name))
	}
	return out, nil
}

// parsedFile is what reading one file gave.
type parsedFile struct {
	file      *file // nil when nothing is usable
	excluded  bool  // by a build constraint
	syntaxErr string
	err       error
}

// parse reads files, several at a time, into n.parsed for load to take.
func (n *Navigator) parse(names []string) {
	var todo []string
	for _, name := range names {
		if _, ok := n.parsed[name]; !ok {
			todo = append(todo, name)
			n.parsed[name] = parsedFile{} // names may repeat
		}
	}
	results := make([]parsedFile, len(todo))
	parallel(len(todo), func(i int) { results[i] = n.parseFile(todo[i]) })
	for i, name := range todo {
		n.parsed[name] = results[i]
	}
}

// parallel calls do for 0 to count-1, on every CPU.
func parallel(count int, do func(i int)) {
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(count, runtime.GOMAXPROCS(0)) {
		wg.Go(func() {
			for i := int(next.Add(1)) - 1; i < count; i = int(next.Add(1)) - 1 {
				do(i)
			}
		})
	}
	wg.Wait()
}

// parseFile reads one file unless a build constraint leaves it out. It
// runs concurrently with itself.
func (n *Navigator) parseFile(name string) parsedFile {
	if err := n.reads(name); err != nil {
		return parsedFile{err: err}
	}
	// MatchFile does not open a file whose name is for another platform,
	// which may then be a dangling link.
	read := sync.OnceValues(func() ([]byte, error) { return os.ReadFile(name) })
	ctx := n.ctx
	ctx.OpenFile = func(string) (io.ReadCloser, error) {
		// It only needs the start of a file, which matters for a large one
		// that it then excludes.
		if st, err := os.Stat(name); err == nil && st.Size() > 64<<10 {
			return os.Open(name)
		}
		src, err := read()
		return io.NopCloser(bytes.NewReader(src)), err
	}
	if ok, err := ctx.MatchFile(filepath.Split(name)); err == nil && !ok {
		return parsedFile{excluded: true}
	}
	// A file MatchFile cannot judge is broken near its package clause: let
	// the parser report what is wrong.
	src, err := read()
	if err != nil {
		return parsedFile{err: err}
	}
	if funcs, ok := bodies(src); ok && len(funcs) > 0 {
		if out := n.parseSource(name, blank(src, funcs)); out.syntaxErr == "" && out.file != nil && areBodies(out.file.ast, funcs) {
			out.file.src, out.file.blanked = src, funcs
			return out
		}
	}
	return n.parseSource(name, src)
}

// parseSource keeps the declarations the parser recovered from a file with
// syntax errors.
func (n *Navigator) parseSource(name string, src []byte) parsedFile {
	var out parsedFile
	f, err := parser.ParseFile(n.fset, name, src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		out.syntaxErr = firstError(err)
	}
	if f != nil && f.Name != nil && f.Name.Name != "" {
		out.file = &file{name: name, rel: n.rel(name), test: strings.HasSuffix(name, "_test.go"), src: src, ast: f}
	}
	return out
}

func firstError(err error) string {
	if list := (scanner.ErrorList)(nil); errors.As(err, &list) && len(list) > 0 {
		return fmt.Sprintf("line %d: %s", list[0].Pos.Line, list[0].Msg)
	}
	return err.Error()
}

func (n *Navigator) noteSyntax(name string, got parsedFile) {
	if got.syntaxErr != "" {
		n.notef("%s: syntax error, declarations may be missing: %s", n.rel(name), got.syntaxErr)
	}
}

// packageName reads only the package clause of what an import path names.
// It returns "" when the package cannot be found.
func (n *Navigator) packageName(path string) string {
	if name, ok := n.names[path]; ok {
		return name
	}
	n.names[path] = ""
	dir := n.dirOf(path)
	if dir == "" {
		return ""
	}
	if ps := n.dirs[dir]; len(ps) > 0 {
		n.names[path] = ps[0].name
		return ps[0].name
	}
	if n.reads(dir) != nil {
		return ""
	}
	files, err := goFiles(dir, true)
	if err != nil {
		return ""
	}
	for _, name := range files {
		if n.reads(name) != nil {
			continue
		}
		if ok, err := n.ctx.MatchFile(filepath.Split(name)); err != nil || !ok {
			continue
		}
		if f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.PackageClauseOnly); err == nil {
			n.names[path] = f.Name.Name
			break
		}
	}
	return n.names[path]
}

// moduleScan lists the files that modulePackages loads.
type moduleScan struct {
	repo   []*resolve.RepoPackage
	root   string // scope with its symlinks resolved, as repo spells it
	module string // the directory of the module that owns root, if any
}

func (s *moduleScan) nested(rp *resolve.RepoPackage) bool {
	return rp.ModuleDir != "" && rp.ModuleDir != s.module
}

// parseModule parses what modulePackages is going to load. A search that
// also needs the package of symbol gets it parsed at the same time.
func (n *Navigator) parseModule(symbol string) error {
	if n.scan == nil {
		inputlog.Tree(n.scope)
		repo, err := n.cfg.ScanRepo(n.scope)
		if err != nil {
			return err
		}
		root, err := filepath.EvalSymlinks(n.scope)
		if err != nil {
			return err
		}
		n.scan = &moduleScan{repo: repo, root: root}
		if name := goMod(root); name != "" {
			n.scan.module = filepath.Dir(name)
		}
	}
	unread := func(dir string) bool {
		_, loaded := n.dirs[dir]
		return !loaded || n.noTests[dir]
	}
	var files []string
	if ref, name := pathpkg.Split(symbol); symbol != "" && !isDir(symbol) {
		for i, c := range name {
			if dir := n.dirOf(ref + name[:i]); c == '.' && i > 0 && dir != "" && unread(dir) {
				names, _ := goFiles(dir, false) // find reports the error
				files = append(files, names...)
				break
			}
		}
	}
	for _, rp := range n.scan.repo {
		if n.scan.nested(rp) || !unread(n.scope+strings.TrimPrefix(rp.Dir, n.scan.root)) {
			continue
		}
		for _, name := range slices.Concat(rp.GoFiles, rp.TestFiles) {
			files = append(files, n.scope+strings.TrimPrefix(name, n.scan.root))
		}
	}
	n.parse(files)
	return nil
}

// modulePackages loads every package of the module that owns the
// Navigator's directory, or of what In chose instead. Nested modules are
// not part of it.
func (n *Navigator) modulePackages() ([]*pkg, error) {
	if n.module != nil {
		return n.module, nil
	}
	if err := n.parseModule(""); err != nil {
		return nil, err
	}
	root, own := n.scope, n.scan.root
	var module []*pkg
	nested := map[string]bool{}
	for _, rp := range n.scan.repo {
		if n.scan.nested(rp) {
			nested[rp.ModuleDir] = true
			continue
		}
		rel, err := filepath.Rel(own, rp.Dir)
		if err != nil {
			return nil, err
		}
		// Spell the directory from root, so a package reached by import
		// path and by this scan is one package.
		path := modulePath(rp)
		if n.path != "" {
			path = pathpkg.Join(n.path, filepath.ToSlash(rel))
		}
		ps, err := n.load(filepath.Join(root, rel), path)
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

// inModule reports whether dir is part of what modulePackages loads.
func (n *Navigator) inModule(dir string) bool {
	rel, err := filepath.Rel(n.scope, dir)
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
