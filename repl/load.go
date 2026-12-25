package repl

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/podhmo/minigo/internal/compile"
	"github.com/podhmo/minigo/internal/index"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/resolve"
	"github.com/podhmo/minigo/syntax"
)

// loadUnit is one :load target — a single .go file or a directory's
// buildable files. Each file is parsed once into its own syntax.File: the
// decls join the repl package block (the prompt calls them unqualified)
// while each file keeps its own import scope, exactly like the files of
// one Go package. The package clause is ignored.
type loadUnit struct {
	origin string // absolute path given to :load (file or directory)
	dir    bool   // origin is a directory
	files  []loadedFile
	// keys are the decl keys the files declare: funcs and types by name,
	// methods as Recv.Name, var/const names.
	keys []string
	// cells are the var/const cells the load's initializers bound — the
	// globals this unit owns (a re-load replacing its own const is no
	// redeclaration; a re-load dropping a var deletes exactly its cell).
	cells map[string]*runtime.Cell
	// shadowed names the unit's keys redefined at the prompt since the
	// load — reload drops them from the file's AST so the newer prompt
	// definition wins. A fresh :load clears it.
	shadowed map[string]bool
	// prevDecls and prevCells keep the prompt definitions the load took
	// over — decl sources (a grouped decl trimmed to the specs it lost)
	// and hoisted cells — so a reload that stops declaring a name, or
	// :unload, brings the prompt definition back.
	prevDecls []string
	prevCells map[string]runtime.Value
}

func (u *loadUnit) declares(key string) bool { return slices.Contains(u.keys, key) }

func (u *loadUnit) hasFile(path string) bool {
	return slices.ContainsFunc(u.files, func(f loadedFile) bool { return f.path == path })
}

type loadedFile struct {
	path string       // absolute
	sf   *syntax.File // parsed once into the engine's FileSet
}

// shadowMark records a prompt input shadowing a loaded decl, so a failed
// input can un-shadow it on rollback.
type shadowMark struct {
	unit *loadUnit
	key  string
}

// Load reads a .go file, or a directory's buildable non-test files, into
// the session (:load) and returns the files it read. Declarations
// become session globals, each file keeps its own imports, and var/const
// initializers and init run once per load. ref is a path, optionally
// quoted, relative to the engine's start directory.
//
// Loading the same ref again replaces what it loaded before; a directory
// also replaces earlier loads of its files. A name redefined at the prompt
// wins until the next load. A failed load leaves the session unchanged.
// [REPL.Unload] reverses a load.
func (r *REPL) Load(ctx context.Context, ref string) ([]string, error) {
	r.noteMutation()
	r.warnings = nil
	ref = unquoteRef(ref)
	if ref == "" {
		return nil, fmt.Errorf("load: missing path")
	}
	origin, err := filepath.Abs(r.anchor(ref))
	if err != nil {
		return nil, fmt.Errorf("load: %w", err)
	}
	st, err := os.Stat(origin)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("load: %s: no such file or directory (:load takes a .go file or a directory; for a package by import path use import or :cd)", ref)
	}
	if err != nil {
		return nil, fmt.Errorf("load: %w", err)
	}
	var paths []string
	if st.IsDir() {
		meta, err := resolve.ReadPackageFiles(origin, "", r.engine.Cfg)
		if err != nil {
			return nil, fmt.Errorf("load: %w", err)
		}
		paths = meta.GoFiles
	} else {
		if !strings.HasSuffix(origin, ".go") {
			return nil, fmt.Errorf("load: %s is not a .go file", ref)
		}
		paths = []string{origin}
		for _, u := range r.loads {
			if u.dir && u.hasFile(origin) {
				return nil, fmt.Errorf("load: %s is part of :load %s — load the directory again to reload it", ref, u.origin)
			}
		}
	}
	// replaces reports whether u is superseded by this load: the same ref
	// again, or — loading a directory — a single-file load of one of its
	// files.
	replaces := func(u *loadUnit) bool {
		return u.origin == origin || (st.IsDir() && !u.dir && slices.Contains(paths, u.origin))
	}

	// the package's own init must have run before a unit's initializers:
	// otherwise the first reload's package init would run them too
	if r.pkg.State() != runtime.Ready {
		if err := r.reload(); err != nil {
			return nil, err
		}
	}

	unit := &loadUnit{origin: origin, dir: st.IsDir(), shadowed: map[string]bool{}, prevCells: map[string]runtime.Value{}}
	owner := map[string]string{}          // decl key -> defining file
	declAt := map[string]token.Position{} // decl key -> where, for duplicate reports
	for _, path := range paths {
		src, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("load: %w", err)
		}
		sf, err := syntax.ParseFile(r.engine.Fset, path, src)
		if err != nil {
			return nil, fmt.Errorf("load: %w", err)
		}
		// like Go, a name declared twice in the package (same file or
		// not) rejects the load — no last-wins inside a load
		for _, d := range sf.AST.Decls {
			for _, k := range declKeys(d, true) {
				at := r.engine.Fset.Position(d.Pos())
				if prev, dup := declAt[k]; dup {
					return nil, fmt.Errorf("load: %s: %s redeclared (previous declaration at %s)", at, k, prev)
				}
				declAt[k] = at
				owner[k] = path
				unit.keys = append(unit.keys, k)
			}
		}
		// imports resolve eagerly, like the prompt's
		_, refs := r.importRefs(sf, filepath.Dir(path))
		for _, ref := range refs {
			if _, err := runtime.MaterializeImport(ref); err != nil {
				return nil, fmt.Errorf("load: %s: import %q: %w", path, ref.Path, err)
			}
		}
		unit.files = append(unit.files, loadedFile{path: path, sf: sf})
	}
	// a name another load already owns is a cross-file redeclaration in
	// Go terms — unload the other ref (or :reset) first
	var superseded []*loadUnit
	for _, u := range r.loads {
		if replaces(u) {
			superseded = append(superseded, u)
			continue
		}
		for _, k := range u.keys {
			if file, dup := owner[k]; dup {
				return nil, fmt.Errorf("load: %s in %s is already declared by :load %s", k, file, u.origin)
			}
		}
	}

	// Snapshot everything the load may touch so a failure restores the
	// session exactly: units, prompt decls, :pin bookkeeping, and the
	// globals of every name involved. Initializers bind fresh cells, so
	// restoring the bindings restores the values.
	touched := slices.Clone(unit.keys)
	for _, u := range superseded {
		touched = append(touched, u.keys...)
	}
	rollback := r.snapshot(touched)

	// a const the prompt (or another file) holds is replaced like any
	// redefinition — but say so, since `C = v` alone traps
	supersededCells := map[string]*runtime.Cell{}
	for _, u := range superseded {
		maps.Copy(supersededCells, u.cells)
	}
	var redecl []string
	for _, k := range unit.keys {
		if gv, ok := r.pkg.Globals.Get(k); ok {
			if c, isCell := gv.(*runtime.Cell); isCell && c.ReadOnly && supersededCells[k] != c {
				redecl = append(redecl, fmt.Sprintf("const %s redeclared by %s (was %v)", k, filepath.Base(owner[k]), r.Display(c.Elem)))
			}
		}
	}

	// The load is the newest definition of each name it declares: prompt
	// decls go (only the specs it declares — the rest of a grouped decl
	// stays), and so do prompt-hoisted cells (they would hide a loaded
	// func/type, since globals resolve before the index) and :pin
	// publications (their repl binding is never evicted otherwise). The
	// unit keeps the prompt decls and cells so release can restore them.
	var kept []string
	for _, d := range r.decls {
		if rest := splitDecl(d, unit.declares, &unit.prevDecls); rest != "" {
			kept = append(kept, rest)
		}
	}
	r.decls = kept
	for _, k := range unit.keys {
		if r.pinnedDecls[k] {
			delete(r.pinnedDecls, k)
			r.pkg.Globals.Delete(k)
		}
		if gv, ok := r.pkg.Globals.Get(k); ok {
			if c, isCell := gv.(*runtime.Cell); isCell {
				if supersededCells[k] != c {
					unit.prevCells[k] = gv
				}
				r.pkg.Globals.Delete(k)
			}
		}
	}
	for _, u := range superseded {
		r.release(u, unit)
	}
	if i := slices.IndexFunc(r.loads, replaces); i >= 0 {
		// take the first superseded unit's place, drop the rest
		r.loads[i] = unit
		r.loads = slices.Concat(r.loads[:i+1], slices.DeleteFunc(slices.Clone(r.loads[i+1:]), replaces))
	} else {
		r.loads = append(r.loads, unit)
	}
	if err := r.reload(); err != nil {
		rollback()
		return nil, err
	}
	if err := r.initUnit(unit); err != nil {
		rollback()
		return nil, err
	}
	unit.cells = map[string]*runtime.Cell{}
	for _, k := range unit.keys {
		if gv, ok := r.pkg.Globals.Get(k); ok {
			if c, isCell := gv.(*runtime.Cell); isCell {
				unit.cells[k] = c
			}
		}
	}
	r.warnings = redecl
	return paths, nil
}

// Unload removes what [REPL.Load] loaded for ref (:unload): its
// declarations and the globals its initializers set, restoring prompt
// definitions the load replaced. ref must name a load as listed by
// [REPL.Loaded]; a single file of a loaded directory cannot be unloaded.
// It returns the unloaded ref's absolute path.
func (r *REPL) Unload(ctx context.Context, ref string) (string, error) {
	r.noteMutation()
	r.warnings = nil
	ref = unquoteRef(ref)
	if ref == "" {
		return "", fmt.Errorf("unload: missing path")
	}
	origin, err := filepath.Abs(r.anchor(ref))
	if err != nil {
		return "", fmt.Errorf("unload: %w", err)
	}
	i := slices.IndexFunc(r.loads, func(u *loadUnit) bool { return u.origin == origin })
	if i < 0 {
		return "", fmt.Errorf("unload: %s is not loaded (:load with no argument lists the loads)", ref)
	}
	u := r.loads[i]
	rollback := r.snapshot(u.keys)
	r.loads = slices.Delete(slices.Clone(r.loads), i, i+1)
	r.release(u, &loadUnit{})
	if err := r.reload(); err != nil {
		rollback()
		return "", err
	}
	return origin, nil
}

// snapshot saves what a load or unload may touch — units, prompt decls,
// :pin bookkeeping, and the globals of keys — and returns the restore.
// Initializers bind fresh cells, so restoring the bindings restores the
// values.
func (r *REPL) snapshot(keys []string) (rollback func()) {
	saved := map[string]runtime.Value{}
	for _, k := range keys {
		if gv, ok := r.pkg.Globals.Get(k); ok {
			saved[k] = gv
		}
	}
	prevLoads := slices.Clone(r.loads)
	prevDecls := slices.Clone(r.decls)
	prevPinned := maps.Clone(r.pinnedDecls)
	return func() {
		r.loads = prevLoads
		r.decls = prevDecls
		r.pinnedDecls = prevPinned
		for _, k := range keys {
			if gv, ok := saved[k]; ok {
				r.pkg.Globals.Set(k, gv)
			} else {
				r.pkg.Globals.Delete(k)
			}
		}
		_ = r.reload() // best effort; the original error is the one that matters
	}
}

// release retires unit u, superseded by next (an empty unit for
// :unload): u's cells for names next does not declare are unbound, and
// the prompt definitions u took over come back — unless next declares
// them too (they pass on to next) or the prompt has redefined the name
// since. Neither u nor the restored values are mutated, so a snapshot
// rollback undoes it.
func (r *REPL) release(u, next *loadUnit) {
	for k, c := range u.cells {
		if gv, ok := r.pkg.Globals.Get(k); ok && gv == runtime.Value(c) && !next.declares(k) {
			r.pkg.Globals.Delete(k)
		}
	}
	defined := map[string]bool{}
	for _, d := range r.decls {
		for _, k := range promptDeclKeys(d) {
			defined[k] = true
		}
	}
	redefined := func(k string) bool {
		if defined[k] {
			return true
		}
		gv, ok := r.pkg.Globals.Get(k)
		_, isCell := gv.(*runtime.Cell)
		return ok && isCell
	}
	// what next took over from the prompt is newer than what u took over
	held := map[string]bool{}
	for k := range next.prevCells {
		held[k] = true
	}
	for _, d := range next.prevDecls {
		for _, k := range promptDeclKeys(d) {
			held[k] = true
		}
	}
	passOn := func(k string) bool { return next.declares(k) && !held[k] }
	for k, v := range u.prevCells {
		switch {
		case held[k]:
		case next.declares(k):
			next.prevCells[k] = v
		case !redefined(k):
			r.pkg.Globals.Set(k, v)
		}
	}
	for _, d := range u.prevDecls {
		if rest := splitDecl(d, passOn, &next.prevDecls); rest != "" {
			if rest := splitDecl(rest, func(k string) bool { return held[k] || redefined(k) }, nil); rest != "" {
				r.decls = append(r.decls, rest)
			}
		}
	}
}

// Loaded returns the absolute paths loaded by [REPL.Load], in load order.
func (r *REPL) Loaded() []string {
	out := make([]string, len(r.loads))
	for i, u := range r.loads {
		out[i] = u.origin
	}
	return out
}

// initUnit runs the unit's var/const initializers (dependency order) and
// init() functions, compiled against the full repl index so they may use
// prompt decls and other loads.
func (r *REPL) initUnit(unit *loadUnit) error {
	p := r.pkg
	inUnit := map[*syntax.File]bool{}
	for _, f := range unit.files {
		if sf, ok := p.FileByName[f.path]; ok {
			inUnit[sf] = true
		}
	}
	view := *runtime.ConcreteIndex(p.Index)
	view.Decls = nil
	view.Inits = nil
	for _, d := range runtime.ConcreteIndex(p.Index).Decls {
		if inUnit[d.File] && (d.Kind == index.VarDecl || d.Kind == index.ConstDecl) {
			view.Decls = append(view.Decls, d)
		}
	}
	for _, d := range runtime.ConcreteIndex(p.Index).Inits {
		if inUnit[d.File] {
			view.Inits = append(view.Inits, d)
		}
	}
	if len(view.Decls) == 0 && len(view.Inits) == 0 {
		return nil
	}
	vp := &runtime.Package{
		Path: p.Path,
		Name: p.Name,
		PackageImage: runtime.PackageImage{
			Fset:       p.Fset,
			Files:      p.Files,
			FileByName: p.FileByName,
			Index:      &view,
		},
		PackageInstance: runtime.PackageInstance{
			Globals:  p.Globals,
			Scopes:   p.Scopes,
			Imports:  p.Imports,
			Specials: p.Specials,
			Types:    p.Types,
		},
	}
	ch, err := compile.InitFunc(vp)
	if err != nil {
		return err
	}
	r.engine.BindCompiles(p, ch)
	return p.RunInit(&runtime.Function{Pkg: p, Name: p.Name + ".__load__", Chunk: ch})
}

// loadedFiles returns every loaded file for a reload. A unit with
// shadowed names gets a copy of its files whose AST drops those decls (a
// var/const name is blanked instead, see dropShadowed); the parsed
// originals stay untouched.
func (r *REPL) loadedFiles() []*syntax.File {
	var out []*syntax.File
	for _, u := range r.loads {
		for _, f := range u.files {
			sf := f.sf
			if len(u.shadowed) > 0 {
				af := *sf.AST
				af.Decls = dropShadowed(sf.AST.Decls, u.shadowed)
				cp := *sf
				cp.AST = &af
				sf = &cp
			}
			out = append(out, sf)
		}
	}
	return out
}

// dropShadowed filters decls (copying any GenDecl it trims) so no
// shadowed key survives. A shadowed var/const name is blanked rather
// than its spec dropped: the spec's other names stay declared, and a
// const group keeps its iota numbering and implicit repetition.
func dropShadowed(decls []ast.Decl, shadowed map[string]bool) []ast.Decl {
	hit := func(keys []string) bool {
		return slices.ContainsFunc(keys, func(k string) bool { return shadowed[k] })
	}
	var out []ast.Decl
	for _, d := range decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok {
			if !hit(declKeys(d, true)) {
				out = append(out, d)
			}
			continue
		}
		var specs []ast.Spec
		changed := false
		for _, spec := range gd.Specs {
			if vs, ok := spec.(*ast.ValueSpec); ok && hit(declKeys(&ast.GenDecl{Tok: gd.Tok, Specs: []ast.Spec{spec}}, true)) {
				cp := *vs
				cp.Names = make([]*ast.Ident, len(vs.Names))
				for i, n := range vs.Names {
					cp.Names[i] = n
					if shadowed[n.Name] {
						cp.Names[i] = &ast.Ident{NamePos: n.NamePos, Name: "_"}
					}
				}
				specs = append(specs, &cp)
				changed = true
				continue
			}
			if hit(declKeys(&ast.GenDecl{Tok: gd.Tok, Specs: []ast.Spec{spec}}, true)) {
				changed = true
				continue
			}
			specs = append(specs, spec)
		}
		switch {
		case !changed:
			out = append(out, gd)
		case len(specs) > 0:
			cp := *gd
			cp.Specs = specs
			out = append(out, &cp)
		}
	}
	return out
}

// splitDecl splits one prompt decl source by key: the specs of a grouped
// decl whose keys take reports move to *taken (when taken is non-nil) as
// a decl of their own, and the rest come back as source — "" when
// nothing is left. A func decl moves whole.
func splitDecl(src string, take func(string) bool, taken *[]string) string {
	fset := token.NewFileSet()
	f, err := syntax.ParseFile(fset, "repl-decl.go", []byte("package repl\n"+src))
	if err != nil || len(f.AST.Decls) != 1 {
		return src
	}
	move := func(s string) {
		if taken != nil {
			*taken = append(*taken, s)
		}
	}
	gd, ok := f.AST.Decls[0].(*ast.GenDecl)
	if !ok {
		if slices.ContainsFunc(declKeys(f.AST.Decls[0], false), take) {
			move(src)
			return ""
		}
		return src
	}
	var keep, moved []ast.Spec
	for _, spec := range gd.Specs {
		if slices.ContainsFunc(declKeys(&ast.GenDecl{Tok: gd.Tok, Specs: []ast.Spec{spec}}, false), take) {
			moved = append(moved, spec)
		} else {
			keep = append(keep, spec)
		}
	}
	if len(moved) == 0 {
		return src
	}
	part := func(specs []ast.Spec) string {
		cp := *gd
		cp.Specs = specs
		return formatNode(fset, &cp)
	}
	move(part(moved))
	if len(keep) == 0 {
		return ""
	}
	return part(keep)
}

// shadowLoaded marks loaded decls the current prompt decl redefines —
// funcs, types and methods, and var/const names a prompt func or type
// takes over. The unit's own cell for such a name is unbound too, or it
// would keep hiding the prompt's definition (globals resolve before the
// index); rollbackSource restores both.
func (r *REPL) shadowLoaded(d ast.Decl) {
	for _, k := range declKeys(d, false) {
		for _, u := range r.loads {
			if !u.declares(k) || u.shadowed[k] {
				continue
			}
			u.shadowed[k] = true
			r.pendingShadow = append(r.pendingShadow, shadowMark{unit: u, key: k})
			if c := u.cells[k]; c != nil {
				if gv, ok := r.pkg.Globals.Get(k); ok && gv == runtime.Value(c) {
					r.pendingUnbind = append(r.pendingUnbind, namedValue{name: k, value: gv})
					r.pkg.Globals.Delete(k)
				}
			}
		}
	}
}

func fileDeclKeys(f *ast.File, withValues bool) []string {
	var out []string
	for _, d := range f.Decls {
		out = append(out, declKeys(d, withValues)...)
	}
	return out
}

// promptDeclKeys lists the keys one accumulated prompt decl declares.
func promptDeclKeys(src string) []string {
	f, err := syntax.ParseFile(token.NewFileSet(), "repl-decl.go", []byte("package repl\n"+src))
	if err != nil {
		return nil
	}
	return fileDeclKeys(f.AST, false)
}

// declKeys names what a top-level decl declares: funcs and types by name,
// methods as Recv.Name; var/const names only when withValues (prompt
// var/const are hoisted cells, handled by hoist rather than as decls).
// init and blank names never collide.
func declKeys(d ast.Decl, withValues bool) []string {
	var out []string
	switch d := d.(type) {
	case *ast.FuncDecl:
		switch {
		case d.Recv != nil:
			if recv := index.ReceiverTypeName(d.Recv); recv != "" {
				out = append(out, recv+"."+d.Name.Name)
			}
		case d.Name.Name != "init" && d.Name.Name != "_":
			out = append(out, d.Name.Name)
		}
	case *ast.GenDecl:
		for _, spec := range d.Specs {
			switch s := spec.(type) {
			case *ast.TypeSpec:
				out = append(out, s.Name.Name)
			case *ast.ValueSpec:
				if !withValues {
					continue
				}
				for _, n := range s.Names {
					if n.Name != "_" {
						out = append(out, n.Name)
					}
				}
			}
		}
	}
	return out
}

// importRefs builds a file's import refs and its named scope. dir is the
// directory the file's imports resolve from — a loaded file's own
// directory (vendoring and module context follow the file); "" means the
// prompt, whose directory imports anchor at the engine's start directory.
func (r *REPL) importRefs(sf *syntax.File, dir string) (scope map[string]*runtime.ImportRef, refs []*runtime.ImportRef) {
	scope = map[string]*runtime.ImportRef{}
	for _, imp := range sf.Imports {
		ref := &runtime.ImportRef{Path: imp.Path, Alias: imp.Alias}
		if path := imp.Path; resolve.LooksLikeDir(path) {
			switch {
			case dir == "":
				path = r.anchor(path)
			case !filepath.IsAbs(path):
				path = filepath.Join(dir, path)
			}
			ref.Load = func(string) (*runtime.Package, error) {
				return r.engine.LoadDir(context.Background(), path)
			}
		} else {
			ref.Load = func(path string) (*runtime.Package, error) {
				return r.engine.LoadPathFrom(context.Background(), dir, path)
			}
			ref.LocateName = func(path string) (string, error) {
				return r.engine.PackageNameFrom(context.Background(), dir, path)
			}
		}
		refs = append(refs, ref)
		if imp.Alias != "_" && imp.Alias != "." {
			scope[imp.LocalName()] = ref
		}
	}
	return scope, refs
}
