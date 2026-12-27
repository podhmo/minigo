package navigate

import (
	"fmt"
	"go/ast"
	"go/doc"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/podhmo/minigo/internal/namesuggest"
)

// File is the outline of one source file.
type File struct {
	File    string  `json:"file"`
	Package string  `json:"package"` // import path
	Decls   []*Decl `json:"decls"`   // in source order; a method follows under its type when both are in the file
}

// Outline lists the declarations of a .go file or of a package, named by
// directory or import path. A package's outline leaves out its test files
// and notes how many there are.
func (n *Navigator) Outline(ref string) ([]*File, error) {
	if strings.HasSuffix(ref, ".go") {
		name := n.abs(ref)
		src, err := os.ReadFile(name)
		if err != nil {
			return nil, err
		}
		got := n.parseSource(name, src)
		n.noteSyntax(name, got)
		f := got.file
		if f == nil {
			return nil, fmt.Errorf("%s: no package clause", ref)
		}
		path := importPath(filepath.Dir(f.name), n.cfg)
		if path == "" {
			path = f.ast.Name.Name
		}
		if f.test && strings.HasSuffix(f.ast.Name.Name, "_test") {
			path += "_test"
		}
		return []*File{n.outline(&pkg{path: path}, f)}, nil
	}
	ps, err := n.packages(ref)
	if err != nil {
		if ps, err = n.modulePackage(ref, err); err != nil {
			return nil, err
		}
	}
	var out []*File
	tests := 0
	for _, p := range ps {
		for _, f := range p.files {
			if f.test {
				tests++
				continue
			}
			out = append(out, n.outline(p, f))
		}
	}
	if tests > 0 {
		n.notef("%s: %d test file(s) not listed; name a file to see its outline", ref, tests)
	}
	return out, nil
}

func (n *Navigator) outline(p *pkg, f *file) *File {
	out := &File{File: n.rel(f.name), Package: p.path}
	types := map[string]*Decl{}
	ds := n.fileDecls(p, f)
	for _, d := range ds {
		if d.Kind == "type" {
			types[d.name] = d
		}
	}
	for _, d := range ds {
		if t := types[d.owner]; d.Kind == "method" && t != nil {
			t.Members = append(t.Members, d)
			continue
		}
		out.Decls = append(out.Decls, d)
	}
	sign(out.Decls)
	return out
}

// Def returns the declarations symbol names, with their doc comments and
// source. There is more than one only when the package declares the same
// name twice, as with init. See [Navigator.find] for how symbol is read.
func (n *Navigator) Def(symbol string) ([]*Decl, error) {
	ds, err := n.find(symbol)
	if err != nil {
		return nil, err
	}
	for i, d := range ds {
		c := *d
		c.Doc = d.doc()
		c.Source, c.SourceLine, c.EndLine = n.source(d)
		ds[i] = &c
	}
	return sign(ds), nil
}

// Binding values of a [Decl] and a [Package].
const (
	BindingSource  = "source"  // minigo interprets the package's source
	BindingBound   = "bound"   // bound to the host
	BindingMissing = "missing" // exists in Go, but the host binding lacks it
)

// Package is the documentation of a package.
type Package struct {
	Path       string  `json:"path"`
	Name       string  `json:"name"`
	Dir        string  `json:"dir"`
	Doc        string  `json:"doc,omitempty"`
	Binding    string  `json:"binding,omitempty"` // BindingSource or BindingBound
	Decls      []*Decl `json:"decls"`             // exported, without methods
	Unexported int     `json:"unexported"`        // how many Decls leaves out
}

// Doc returns the documentation of a package or a symbol; one of the
// results is nil. Decl.Binding tells whether a script can use a top-level
// name; it is empty for methods and fields, which are not looked up.
func (n *Navigator) Doc(ref string) (*Package, []*Decl, error) {
	if ps, err := n.packages(ref); err == nil {
		return n.packageDoc(ps[0]), nil, nil
	}
	ds, err := n.find(ref)
	if err != nil {
		if ps, perr := n.modulePackage(ref, err); perr == nil {
			return n.packageDoc(ps[0]), nil, nil
		}
		return nil, nil, err
	}
	for i, d := range ds {
		c := *d
		c.Doc, c.Binding = d.doc(), n.binding(d)
		if d.Kind == "type" {
			for _, m := range slices.Concat(n.members(d), n.methods(d)) {
				if m.exported() {
					mc := *m
					mc.Doc = synopsis(m.doc())
					c.Members = append(c.Members, &mc)
				}
			}
		}
		ds[i] = &c
	}
	return nil, sign(ds), nil
}

func (n *Navigator) packageDoc(p *pkg) *Package {
	out := &Package{Path: p.path, Name: p.name, Dir: n.rel(p.dir)}
	for _, f := range p.files {
		if text := strings.TrimSpace(f.ast.Doc.Text()); text != "" && !f.test {
			if out.Doc != "" {
				out.Doc += "\n\n"
			}
			out.Doc += text
		}
	}
	if n.Bound != nil {
		out.Binding = BindingSource
		if _, ok := n.Bound(p.path); ok {
			out.Binding = BindingBound
		}
	}
	for _, d := range n.all(p) {
		switch {
		case d.Test || d.Kind == "method":
		case !d.exported():
			out.Unexported++
		default:
			c := *d
			c.Doc, c.Binding = synopsis(d.doc()), n.binding(d)
			out.Decls = append(out.Decls, &c)
		}
	}
	sign(out.Decls)
	return out
}

func (n *Navigator) binding(d *Decl) string {
	if n.Bound == nil || d.owner != "" {
		return ""
	}
	names, ok := n.Bound(d.pkg.path)
	switch {
	case !ok:
		return BindingSource
	case slices.Contains(names, d.name):
		return BindingBound
	case d.exported():
		return BindingMissing
	}
	return ""
}

// Symbols returns the top-level declarations and methods of the module,
// those an interface type writes out included, whose Name or Type.Method
// contains text, ignoring case: exact names
// first, then prefixes, then the rest, each in path order. total counts
// the matches before limit cut them; a limit of 0 keeps all.
func (n *Navigator) Symbols(text string, limit int) (ds []*Decl, total int, err error) {
	ps, err := n.modulePackages()
	if err != nil {
		return nil, 0, err
	}
	text = strings.ToLower(text)
	var ranked [3][]*Decl
	match := func(d *Decl) {
		if r := d.rank(text); r < len(ranked) {
			ranked[r] = append(ranked[r], d)
		}
	}
	for _, p := range ps {
		for _, d := range n.all(p) {
			match(d)
			for _, m := range n.members(d) {
				if m.Kind == "method" {
					match(m)
				}
			}
		}
	}
	ds = slices.Concat(ranked[0], ranked[1], ranked[2])
	total = len(ds)
	if limit > 0 && total > limit {
		ds = ds[:limit]
	}
	return sign(ds), total, nil
}

// rank orders the matches of [Navigator.Symbols]: 0 for an exact name, 1 for
// a prefix, 2 for any other match, and 3 for none. text is in lower case.
func (d *Decl) rank(text string) int {
	local, name := strings.ToLower(d.local()), strings.ToLower(d.name)
	switch {
	case local == text || name == text:
		return 0
	case strings.HasPrefix(local, text) || strings.HasPrefix(name, text):
		return 1
	case strings.Contains(local, text):
		return 2
	}
	return 3
}

// AmbiguousError reports a symbol that names several declarations.
type AmbiguousError struct {
	Symbol     string
	Candidates []*Decl
}

func (e *AmbiguousError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s is ambiguous; name one of:", e.Symbol)
	const most = 20
	for i, d := range e.Candidates {
		if i == most {
			fmt.Fprintf(&b, "\n  ... and %d more", len(e.Candidates)-most)
			break
		}
		fmt.Fprintf(&b, "\n  %s  (%s:%d)", d.Symbol, d.File, d.Line)
	}
	return b.String()
}

// methodExpr matches a method spelled with its receiver in parentheses:
// (*T).M, pkg.(*T).M, or (*import/path.T).M as go/types prints it. Type
// arguments, as in (*T[K, V]).M, are not part of the name.
var methodExpr = regexp.MustCompile(`^(.*\.)?\(\*?([^()\[\]]+)(?:\[.*\])?\)\.([^.()/]+)$`)

// plain spells such a method the way find reads it, as T.M.
func plain(symbol string) string { return methodExpr.ReplaceAllString(symbol, "$1$2.$3") }

// PackageError reports a package where a symbol was asked for.
type PackageError struct{ Ref string }

func (e *PackageError) Error() string {
	return fmt.Sprintf("%s is a package, not a symbol; write %[1]s.Name or %[1]s.Type.Member", e.Ref)
}

// find resolves a symbol: import/path.Name, ./dir.Name, or either with
// .Member for a method, field or interface method. When the part before
// the name is no importable package it may also be left out, or be a
// package name or the end of an import path of the module; that must leave
// one symbol, or the error is an [AmbiguousError]. The error for a package
// is a [PackageError].
func (n *Navigator) find(symbol string) ([]*Decl, error) {
	ds, err := n.findSymbol(plain(symbol))
	if _, ambiguous := err.(*AmbiguousError); err == nil || ambiguous {
		return ds, err
	}
	if _, perr := n.packages(symbol); perr != nil {
		if _, perr = n.modulePackage(symbol, perr); perr != nil {
			return nil, err
		}
	}
	return nil, &PackageError{Ref: symbol}
}

func (n *Navigator) findSymbol(symbol string) ([]*Decl, error) {
	slash := strings.LastIndex(symbol, "/")
	dir, segs := symbol[:slash+1], strings.Split(symbol[slash+1:], ".")
	if slices.Contains(segs[1:], "") || segs[len(segs)-1] == "" || strings.Contains(symbol, ":") {
		return nil, fmt.Errorf("%s: not a symbol; write import/path.Name or import/path.Type.Member", symbol)
	}

	// An import path may contain dots after its last slash, so try both a
	// top-level name and a member.
	var missing error
	for k := 1; k <= 2 && k < len(segs); k++ {
		ref, names := dir+strings.Join(segs[:len(segs)-k], "."), segs[len(segs)-k:]
		ps, err := n.packages(ref)
		if err != nil {
			continue
		}
		for _, p := range ps {
			if ds := n.lookup(p, names); len(ds) > 0 {
				return ds, nil
			}
		}
		if missing == nil || k == 2 {
			missing = fmt.Errorf("package %s has no %s%s", ps[0].path, strings.Join(names, "."), n.hint(ps, names))
		}
	}
	if strings.HasPrefix(symbol, ".") || filepath.IsAbs(symbol) {
		if missing == nil {
			missing = fmt.Errorf("%s: no Go package in that directory", symbol)
		}
		return nil, missing
	}

	mod, err := n.modulePackages()
	if err != nil {
		return nil, err
	}
	var found []*Decl
	for k := 1; k <= 2 && k <= len(segs); k++ {
		ref, names := dir+strings.Join(segs[:len(segs)-k], "."), segs[len(segs)-k:]
		if k == len(segs) && dir != "" {
			continue // "a/b" names no symbol
		}
		for _, p := range mod {
			if ref == "" || p.name == ref || strings.HasSuffix("/"+p.path, "/"+ref) {
				found = append(found, n.lookup(p, names)...)
			}
		}
	}
	if len(found) == 0 {
		if missing != nil {
			return nil, missing
		}
		where, text := "module "+n.loc.ModulePath(), segs[len(segs)-1]
		if n.path != "" {
			where, text = n.path, "--in "+n.path+" "+text
		} else if n.scope != n.loc.RootDir() {
			where = n.rel(n.scope)
			if !isDir(where) {
				where = "./" + where
			}
			text = "--in " + where + " " + text
		}
		return nil, fmt.Errorf("no symbol %s in %s, and no package it could belong to%s; search with: minigo inspect symbols %s", symbol, where, n.hint(mod, segs), text)
	}
	for _, d := range found[1:] {
		if d.Symbol != found[0].Symbol {
			return nil, &AmbiguousError{Symbol: symbol, Candidates: found}
		}
	}
	return found, nil
}

// searched finds the symbol that a search of the whole module is about.
func (n *Navigator) searched(symbol string) (*Decl, error) {
	if err := n.parseModule(plain(symbol)); err != nil {
		return nil, err
	}
	ds, err := n.find(symbol)
	if err != nil {
		return nil, err
	}
	return ds[0], nil
}

// lookup returns what names, a top-level name or a type and its member,
// declares in p.
func (n *Navigator) lookup(p *pkg, names []string) []*Decl {
	var out []*Decl
	for _, d := range n.all(p) {
		switch {
		case len(names) == 1:
			if d.owner == "" && d.name == names[0] {
				out = append(out, d)
			}
		case d.owner == names[0] && d.name == names[1]:
			out = append(out, d)
		case d.Kind == "type" && d.name == names[0]:
			for _, m := range n.members(d) {
				if m.name == names[1] {
					out = append(out, m)
				}
			}
		}
	}
	return out
}

// methods returns the methods declared on t outside its test files.
func (n *Navigator) methods(t *Decl) []*Decl {
	var out []*Decl
	for _, d := range n.all(t.pkg) {
		if d.Kind == "method" && d.owner == t.name && (!d.Test || t.Test) {
			out = append(out, d)
		}
	}
	return out
}

// hint suggests close names for a failed lookup, and says where a
// promoted member would be declared.
func (n *Navigator) hint(ps []*pkg, names []string) string {
	var near namesuggest.Collector
	var embedded []string
	for _, p := range ps {
		for _, d := range n.all(p) {
			near.Add(d.local())
			if len(names) == 2 && d.Kind == "type" && d.name == names[0] {
				for _, m := range n.members(d) {
					near.Add(m.local())
					if f, ok := m.node.(*ast.Field); ok && len(f.Names) == 0 {
						embedded = append(embedded, oneLine(f.Type))
					}
				}
			}
		}
	}
	out := namesuggest.Suffix(namesuggest.Merge(near.Candidates(strings.Join(names, "."), 4)))
	if len(embedded) > 0 {
		out += fmt.Sprintf("; %s embeds %s, whose members are found under their own type", names[0], strings.Join(embedded, ", "))
	}
	return out
}

// abs resolves a file or directory argument.
func (n *Navigator) abs(name string) string {
	if filepath.IsAbs(name) {
		return filepath.Clean(name)
	}
	return filepath.Join(n.cwd, filepath.FromSlash(name))
}

// isDir reports whether ref is spelled as a directory: ., ./dir, /abs/dir.
func isDir(ref string) bool {
	return ref == "." || ref == ".." || strings.HasPrefix(ref, "./") || strings.HasPrefix(ref, "../") || filepath.IsAbs(ref)
}

// packages loads a package named by directory (., ./dir, /abs/dir) or
// import path. A path ending in _test may name an external test package.
func (n *Navigator) packages(ref string) ([]*pkg, error) {
	if isDir(ref) {
		return n.nonEmpty(n.abs(ref), "", ref)
	}
	if ref == "" {
		return nil, fmt.Errorf("empty package reference")
	}
	dir, err := n.loc.FindPackageDir(ref)
	if err != nil {
		if base, ok := strings.CutSuffix(ref, "_test"); ok {
			if ps, err := n.packages(base); err == nil && len(ps) == 2 {
				return ps[1:], nil
			}
		}
		return nil, fmt.Errorf("package %s not found: %w", ref, err)
	}
	return n.nonEmpty(dir, ref, ref)
}

func (n *Navigator) nonEmpty(dir, path, ref string) ([]*pkg, error) {
	ps, err := n.load(dir, path)
	if err != nil {
		return nil, err
	}
	if len(ps) == 0 {
		return nil, fmt.Errorf("no Go files to read in %s", ref)
	}
	return ps, nil
}

// modulePackage finds the module's package whose import path ends in ref,
// for a ref that failed with err.
func (n *Navigator) modulePackage(ref string, err error) ([]*pkg, error) {
	if strings.HasPrefix(ref, ".") || filepath.IsAbs(ref) {
		return nil, err
	}
	mod, merr := n.modulePackages()
	if merr != nil {
		return nil, merr
	}
	var dirs, paths []string
	for _, p := range mod {
		if strings.HasSuffix(p.path, "/"+ref) {
			dirs, paths = append(dirs, p.dir), append(paths, p.path)
		}
	}
	switch len(dirs) {
	case 0:
		return nil, err
	case 1:
		return n.dirs[dirs[0]], nil
	}
	return nil, fmt.Errorf("package %s is ambiguous; name one of: %s", ref, strings.Join(paths, ", "))
}

// synopsis is the first sentence of a doc comment.
func synopsis(text string) string { return new(doc.Package).Synopsis(text) }
