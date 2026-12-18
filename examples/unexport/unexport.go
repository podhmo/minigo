package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/podhmo/minigo/resolve"
	"github.com/podhmo/minigo/syntax"
)

// symbol names a package-level declaration by import path and name.
type symbol struct {
	Path string
	Name string
}

func (s symbol) String() string { return s.Path + "." + s.Name }

// file is one parsed source file of the module (or of vendor/ or a nested
// module, which are only read for references).
type file struct {
	Path      string
	Src       []byte
	Syn       *syntax.File
	Test      bool
	Generated bool
	scopes    *syntax.LocalScopes
}

func (f *file) ast() *ast.File { return f.Syn.AST }

func (f *file) locals() *syntax.LocalScopes {
	if f.scopes == nil {
		f.scopes = syntax.NewLocalScopes(f.Syn.AST)
	}
	return f.scopes
}

// pkg is one package directory of the module. Files holds the files whose
// package clause is the directory's package (in-package tests included);
// Others holds the rest (external tests, `//go:build ignore` programs),
// which can only reach the package through an import.
type pkg struct {
	ImportPath string
	Dir        string
	Name       string
	Files      []*file
	Others     []*file

	types map[string]*ast.TypeSpec // package-level type specs by name
	names map[string]bool          // every package-level name, unexported ones included
	enums map[string]string        // const name → the package type it is a value of (see enumMembers)
}

// Module is the analysed main module.
type Module struct {
	Dir  string // module root (the directory holding go.mod)
	Path string // module path

	fset      *token.FileSet
	pkgs      map[string]*pkg  // by import path
	order     []*pkg           // sorted by directory
	readers   []*file          // files read for references only: vendor/, nested modules
	unparsed  []unparsedImport // readers that failed to parse but import the module
	keepAPI   bool
	keepEnums bool
}

// Options controls Load.
type Options struct {
	// Nested also reads the packages of nested modules under the module
	// root for references to the main module. They are never rewritten.
	Nested bool
	// KeepAPI keeps a type that the exported API of a symbol keeping its
	// name mentions (a parameter, result, exported field or method
	// signature), so the package's API never hands out a type its
	// importers cannot name. Packages under internal/ and package main
	// are exempt: nothing outside the module imports them.
	KeepAPI bool
	// KeepEnums treats enum-like constants as public interface: a type
	// with at least one constant of its own (see enumMembers) keeps its
	// name, and so do its exported constants.
	KeepEnums bool
}

// Load parses every package of the module rooted at (or above) dir. It
// never reads the module cache: imports that do not name a package of the
// module are only matched by path, never located. Build constraints are
// ignored on purpose so that files for every platform are seen.
func Load(dir string, opts Options) (*Module, error) {
	root, err := moduleRoot(dir)
	if err != nil {
		return nil, err
	}
	m := &Module{Dir: root, Path: resolve.ModulePath(root), fset: token.NewFileSet(), pkgs: map[string]*pkg{}, keepAPI: opts.KeepAPI, keepEnums: opts.KeepEnums}
	if m.Path == "" {
		return nil, fmt.Errorf("%s: go.mod declares no module path", root)
	}
	repo, err := resolve.ScanRepo(root)
	if err != nil {
		return nil, err
	}
	var nested []*resolve.RepoPackage
	for _, rp := range repo {
		if rp.ModuleDir != m.Dir {
			nested = append(nested, rp)
			continue
		}
		p, err := m.loadPackage(rp)
		if err != nil {
			return nil, err
		}
		if p != nil {
			m.pkgs[p.ImportPath] = p
			m.order = append(m.order, p)
		}
	}
	if err := m.loadVendor(); err != nil {
		return nil, err
	}
	if opts.Nested {
		for _, rp := range nested {
			for _, path := range append(append([]string{}, rp.GoFiles...), rp.TestFiles...) {
				if err := m.addReader(path); err != nil {
					return nil, err
				}
			}
		}
	}
	return m, nil
}

func moduleRoot(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if abs, err = filepath.EvalSymlinks(abs); err != nil {
		return "", err
	}
	for d := abs; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d, nil
		}
		if filepath.Dir(d) == d {
			return "", fmt.Errorf("%s: no go.mod at or above it", dir)
		}
	}
}

func (m *Module) parse(path string) (*file, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	sf, err := syntax.ParseFile(m.fset, path, src)
	if err != nil {
		return nil, err
	}
	return &file{
		Path:      path,
		Src:       src,
		Syn:       sf,
		Test:      strings.HasSuffix(path, "_test.go"),
		Generated: ast.IsGenerated(sf.AST),
	}, nil
}

func (m *Module) loadPackage(rp *resolve.RepoPackage) (*pkg, error) {
	var files []*file
	for _, path := range append(append([]string{}, rp.GoFiles...), rp.TestFiles...) {
		f, err := m.parse(path)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	name := primaryName(files)
	if name == "" {
		return nil, nil
	}
	p := &pkg{ImportPath: rp.ImportPath, Dir: rp.Dir, Name: name, types: map[string]*ast.TypeSpec{}, names: map[string]bool{}}
	for _, f := range files {
		if f.ast().Name.Name == name {
			p.Files = append(p.Files, f)
		} else {
			p.Others = append(p.Others, f)
		}
	}
	for _, f := range p.Files {
		for _, d := range f.ast().Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name.Name != "init" && d.Name.Name != "_" {
					p.names[d.Name.Name] = true
				}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.TypeSpec:
						p.names[s.Name.Name] = true
						p.types[s.Name.Name] = s
					case *ast.ValueSpec:
						for _, n := range s.Names {
							p.names[n.Name] = true
						}
					}
				}
			}
		}
	}
	p.enums = enumMembers(p)
	return p, nil
}

// primaryName picks the directory's package name: the most common clause
// among non-test files (ties go to a name other than main, since a stray
// `//go:build ignore` main is the usual odd one out), else the test files'
// clause without its _test suffix.
func primaryName(files []*file) string {
	count := map[string]int{}
	for _, f := range files {
		if !f.Test {
			count[f.ast().Name.Name]++
		}
	}
	if len(count) == 0 {
		for _, f := range files {
			count[strings.TrimSuffix(f.ast().Name.Name, "_test")]++
		}
	}
	best := ""
	for name, n := range count {
		switch {
		case best == "", n > count[best]:
			best = name
		case n == count[best] && (best == "main" || (name != "main" && name < best)):
			best = name
		}
	}
	return best
}

// loadVendor reads vendor/ only as far as needed: every file's imports are
// parsed, and only a file that imports a package of the module is parsed
// in full and scanned for references. Vendored code is never rewritten.
func (m *Module) loadVendor() error {
	vdir := filepath.Join(m.Dir, "vendor")
	if st, err := os.Stat(vdir); err != nil || !st.IsDir() {
		return nil
	}
	return filepath.WalkDir(vdir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		_, imps, err := syntax.ParseImports(token.NewFileSet(), path, src)
		if err != nil {
			return nil // a broken vendored file cannot be importing us in a way that builds
		}
		for _, imp := range imps {
			if m.pkgs[imp.Path] != nil {
				return m.addReader(path)
			}
		}
		return nil
	})
}

func (m *Module) addReader(path string) error {
	f, err := m.parse(path)
	if err == nil {
		m.readers = append(m.readers, f)
		return nil
	}
	// A file this parser cannot read (newer syntax behind a build tag,
	// say) may still refer to the module: if it imports a package of the
	// module, every exported name of that package counts as used.
	src, rerr := os.ReadFile(path)
	if rerr != nil {
		return rerr
	}
	_, imps, ierr := syntax.ParseImports(token.NewFileSet(), path, src)
	if ierr != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	for _, imp := range imps {
		if m.pkgs[imp.Path] != nil {
			m.unparsed = append(m.unparsed, unparsedImport{file: path, path: imp.Path})
		}
	}
	return nil
}

// unparsedImport is an import of a module package by a file that could
// not be parsed.
type unparsedImport struct {
	file string
	path string
}

// Reason says why an exported symbol keeps its name.
type Reason struct {
	Why string
	At  string // a position backing the reason, when there is one
}

// Candidate is one exported symbol considered for unexporting.
type Candidate struct {
	Sym     symbol
	Kind    string // func, type, var, const
	Pos     token.Position
	NewName string
	Keep    *Reason // nil when the symbol can be unexported
	edits   []edit
	decl    ast.Node // *ast.FuncDecl, *ast.TypeSpec or *ast.ValueSpec
	file    *file
}

type edit struct {
	file *file
	off  int
	old  string
	new  string
	doc  bool // the leading word of a doc comment
}

// Plan lists every exported package-level symbol of the selected packages
// with its verdict.
type Plan struct {
	Candidates []*Candidate
	m          *Module
}

// Analyze builds the plan. match selects the packages whose symbols are
// considered (nil: all); ignore marks packages whose symbols are treated
// as if each carried //unexport:ignore (nil: none); ignoreName does the
// same for the symbols whose name it matches, returning the pattern that
// matched (nil: none). References are always collected from the whole
// module, ignored packages included.
func (m *Module) Analyze(match, ignore func(dir string) bool, ignoreName func(name string) string) *Plan {
	uses := m.collectUses()
	embedded := m.collectEmbedded()
	pinned := m.collectDirectives()

	plan := &Plan{m: m}
	for _, p := range m.order {
		if match != nil && !match(p.Dir) {
			continue
		}
		cands := m.candidates(p)
		if ignore != nil && ignore(p.Dir) {
			for _, c := range cands {
				if c.Keep == nil {
					c.Keep = &Reason{Why: "in a package excluded by -ignore"}
				}
			}
		}
		if ignoreName != nil {
			for _, c := range cands {
				if c.Keep == nil {
					if pat := ignoreName(c.Sym.Name); pat != "" {
						c.Keep = &Reason{Why: "matched -ignore-name " + pat}
					}
				}
			}
		}
		if m.keepEnums {
			keepEnums(p, cands)
		}
		taken := map[string]*Candidate{}
		for _, c := range cands {
			switch {
			case uses[c.Sym].Why != "":
				r := uses[c.Sym]
				c.Keep = &r
			case pinned[c.Sym].Why != "":
				r := pinned[c.Sym]
				c.Keep = &r
			case embedded[c.Sym] != "":
				c.Keep = &Reason{Why: "embedded as a struct field (its field name would change)", At: embedded[c.Sym]}
			}
			if c.Keep == nil {
				c.Keep = m.checkRename(p, c)
			}
			if c.Keep == nil {
				if prev := taken[c.NewName]; prev != nil {
					c.Keep = &Reason{Why: fmt.Sprintf("%s would also become %s", prev.Sym.Name, c.NewName)}
				} else {
					taken[c.NewName] = c
				}
			}
		}
		if m.keepAPI && !apiExempt(p) {
			m.keepAPISurface(p, cands)
		}
		plan.Candidates = append(plan.Candidates, cands...)
	}
	return plan
}

// candidates lists the exported package-level declarations of p.
func (m *Module) candidates(p *pkg) []*Candidate {
	var out []*Candidate
	var groupDoc, lineComment *ast.CommentGroup // the enclosing GenDecl's doc, the spec's line comment
	add := func(f *file, decl ast.Node, id *ast.Ident, kind string, doc *ast.CommentGroup) *Candidate {
		if !id.IsExported() {
			return nil
		}
		c := &Candidate{
			Sym:     symbol{p.ImportPath, id.Name},
			Kind:    kind,
			Pos:     m.fset.Position(id.Pos()),
			NewName: lowerName(id.Name),
			decl:    decl,
			file:    f,
		}
		switch {
		case f.Generated:
			c.Keep = &Reason{Why: "declared in a generated file"}
		case fileIgnored(f) || hasIgnore(doc) || hasIgnore(groupDoc) || hasIgnore(lineComment):
			c.Keep = &Reason{Why: "marked " + ignoreDirective}
		}
		c.edits = append(c.edits, m.identEdit(f, id, c.NewName))
		if e, ok := m.docEdit(f, doc, id.Name, c.NewName); ok {
			c.edits = append(c.edits, e)
		}
		out = append(out, c)
		return c
	}
	for _, f := range p.Files {
		for _, d := range f.ast().Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv != nil {
					continue
				}
				if f.Test && isTestFunc(d.Name.Name) {
					continue
				}
				groupDoc, lineComment = nil, nil
				add(f, d, d.Name, "func", d.Doc)
			case *ast.GenDecl:
				kind := strings.ToLower(d.Tok.String())
				groupDoc = d.Doc
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.TypeSpec:
						lineComment = s.Comment
						doc := s.Doc
						if doc == nil && len(d.Specs) == 1 {
							doc = d.Doc
						}
						add(f, s, s.Name, kind, doc)
					case *ast.ValueSpec:
						lineComment = s.Comment
						doc := s.Doc
						if doc == nil && len(d.Specs) == 1 && len(s.Names) == 1 {
							doc = d.Doc
						}
						for _, n := range s.Names {
							add(f, s, n, kind, doc)
						}
					}
				}
			}
		}
	}
	return out
}

func isTestFunc(name string) bool {
	for _, prefix := range []string{"Test", "Benchmark", "Example", "Fuzz"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func (m *Module) identEdit(f *file, id *ast.Ident, newName string) edit {
	return edit{file: f, off: m.fset.Position(id.Pos()).Offset, old: id.Name, new: newName}
}

// docEdit renames the leading word of a doc comment ("Foo does ..." →
// "foo does ...") so the comment keeps matching the declaration.
func (m *Module) docEdit(f *file, doc *ast.CommentGroup, oldName, newName string) (edit, bool) {
	if doc == nil || len(doc.List) == 0 {
		return edit{}, false
	}
	c := doc.List[0]
	text := c.Text
	var skip int
	switch {
	case strings.HasPrefix(text, "//"):
		skip = 2
	case strings.HasPrefix(text, "/*"):
		skip = 2
	default:
		return edit{}, false
	}
	rest := text[skip:]
	trimmed := strings.TrimLeft(rest, " \t")
	skip += len(rest) - len(trimmed)
	// "A Foo is ..." / "An Foo ..." / "The Foo ..." keep their article.
	for _, article := range []string{"A ", "An ", "The "} {
		if strings.HasPrefix(trimmed, article+oldName) {
			skip += len(article)
			trimmed = trimmed[len(article):]
			break
		}
	}
	if !strings.HasPrefix(trimmed, oldName) {
		return edit{}, false
	}
	if r, _ := utf8.DecodeRuneInString(trimmed[len(oldName):]); isIdentRune(r) {
		return edit{}, false
	}
	off := m.fset.Position(c.Pos()).Offset + skip
	return edit{file: f, off: off, old: oldName, new: newName, doc: true}, true
}

func isIdentRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// lowerName turns an exported name into its unexported spelling following
// Go's initialism convention: Foo → foo, HTTPClient → httpClient,
// ID → id, URLs → urls.
func lowerName(name string) string {
	runes := []rune(name)
	n := 0
	for n < len(runes) && unicode.IsUpper(runes[n]) {
		n++
	}
	switch {
	case n == len(runes):
		// all caps: ID → id
	case n > 1 && unicode.IsLower(runes[n]):
		// HTTPClient: the last capital starts the next word, but keep
		// a plural "s" with its initialism (URLs → urls).
		if !(runes[n] == 's' && n+1 == len(runes)) {
			n--
		} else {
			n++
		}
	}
	for i := 0; i < n; i++ {
		runes[i] = unicode.ToLower(runes[i])
	}
	return string(runes)
}

// collectUses records, for every symbol of the module referenced from
// another package, where it was first seen. A reference is pkg.Name where
// pkg is the file-local name of an import of a module package; a dot
// import marks every exported name of the package used.
func (m *Module) collectUses() map[symbol]Reason {
	uses := map[symbol]Reason{}
	mark := func(s symbol, why string, at token.Pos) {
		if _, ok := uses[s]; !ok {
			uses[s] = Reason{Why: why, At: m.rel(m.fset.Position(at))}
		}
	}
	scan := func(f *file, from string) {
		local := map[string]*pkg{}
		for _, imp := range f.Syn.Imports {
			target := m.pkgs[imp.Path]
			if target == nil {
				continue // not ours: never located, never read
			}
			switch imp.Alias {
			case "_":
			case ".":
				for name := range target.names {
					if ast.IsExported(name) {
						mark(symbol{target.ImportPath, name}, "dot-imported by "+from, imp.Pos)
					}
				}
			case "":
				local[target.Name] = target
			default:
				local[imp.Alias] = target
			}
		}
		if len(local) == 0 {
			return
		}
		ast.Inspect(f.ast(), func(n ast.Node) bool {
			se, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			x, ok := se.X.(*ast.Ident)
			if !ok {
				return true
			}
			target := local[x.Name]
			if target == nil || f.locals().At(x.Name, x.Pos()) {
				return true
			}
			mark(symbol{target.ImportPath, se.Sel.Name}, "used by "+from, se.Sel.Pos())
			return true
		})
	}
	for _, p := range m.order {
		for _, f := range p.Files {
			scan(f, p.ImportPath)
		}
		for _, f := range p.Others {
			scan(f, p.ImportPath+" ("+f.ast().Name.Name+")")
		}
	}
	for _, f := range m.readers {
		scan(f, m.rel(token.Position{Filename: filepath.Dir(f.Path)}))
	}
	for _, u := range m.unparsed {
		for name := range m.pkgs[u.path].names {
			if ast.IsExported(name) {
				s := symbol{u.path, name}
				if _, ok := uses[s]; !ok {
					uses[s] = Reason{Why: "imported by a file that does not parse", At: m.rel(token.Position{Filename: u.file})}
				}
			}
		}
	}
	return uses
}

// collectEmbedded finds types of the module embedded in a struct anywhere
// in the module: unexporting one renames the field, and a selector on the
// field from another package cannot be seen without type information.
func (m *Module) collectEmbedded() map[symbol]string {
	out := map[symbol]string{}
	for _, p := range m.order {
		for _, f := range append(append([]*file{}, p.Files...), p.Others...) {
			local := m.importLocals(f)
			ast.Inspect(f.ast(), func(n ast.Node) bool {
				st, ok := n.(*ast.StructType)
				if !ok {
					return true
				}
				for _, fld := range st.Fields.List {
					if len(fld.Names) > 0 {
						continue
					}
					var s symbol
					switch t := baseTypeExpr(fld.Type).(type) {
					case *ast.Ident:
						if f.ast().Name.Name != p.Name || f.locals().At(t.Name, t.Pos()) {
							continue
						}
						s = symbol{p.ImportPath, t.Name}
					case *ast.SelectorExpr:
						x, ok := t.X.(*ast.Ident)
						if !ok || local[x.Name] == nil {
							continue
						}
						s = symbol{local[x.Name].ImportPath, t.Sel.Name}
					default:
						continue
					}
					if _, ok := out[s]; !ok {
						out[s] = m.rel(m.fset.Position(fld.Pos()))
					}
				}
				return true
			})
		}
	}
	return out
}

func baseTypeExpr(e ast.Expr) ast.Expr {
	for {
		switch t := e.(type) {
		case *ast.StarExpr:
			e = t.X
		case *ast.ParenExpr:
			e = t.X
		case *ast.IndexExpr:
			e = t.X
		case *ast.IndexListExpr:
			e = t.X
		default:
			return e
		}
	}
}

func (m *Module) importLocals(f *file) map[string]*pkg {
	local := map[string]*pkg{}
	for _, imp := range f.Syn.Imports {
		target := m.pkgs[imp.Path]
		if target == nil || imp.Alias == "_" || imp.Alias == "." {
			continue
		}
		if imp.Alias != "" {
			local[imp.Alias] = target
		} else {
			local[target.Name] = target
		}
	}
	return local
}

var (
	linknameRe = regexp.MustCompile(`^//go:linkname\s+(\S+)(?:\s+(\S+))?`)
	exportRe   = regexp.MustCompile(`^//export\s+(\S+)`)
	generateRe = regexp.MustCompile(`^//go:generate\s`)
)

// collectDirectives pins names that a directive refers to by spelling:
// //go:linkname (both sides), cgo //export, and words of //go:generate
// lines (stringer -type=Color names the type it reads).
func (m *Module) collectDirectives() map[symbol]Reason {
	out := map[symbol]Reason{}
	pin := func(s symbol, why string, at token.Pos) {
		if _, ok := out[s]; !ok {
			out[s] = Reason{Why: why, At: m.rel(m.fset.Position(at))}
		}
	}
	linkTarget := func(ref string, at token.Pos) {
		i := strings.LastIndex(ref, ".")
		if i < 0 {
			return
		}
		pin(symbol{ref[:i], ref[i+1:]}, "named by //go:linkname", at)
	}
	scan := func(f *file, p *pkg) {
		for _, cg := range f.ast().Comments {
			for _, c := range cg.List {
				switch {
				case linknameRe.MatchString(c.Text):
					sm := linknameRe.FindStringSubmatch(c.Text)
					if p != nil {
						pin(symbol{p.ImportPath, sm[1]}, "named by //go:linkname", c.Pos())
					}
					if sm[2] != "" {
						linkTarget(sm[2], c.Pos())
					}
				case p != nil && exportRe.MatchString(c.Text):
					pin(symbol{p.ImportPath, exportRe.FindStringSubmatch(c.Text)[1]}, "named by cgo //export", c.Pos())
				case p != nil && generateRe.MatchString(c.Text):
					for _, w := range identWords(c.Text) {
						if ast.IsExported(w) && p.names[w] {
							pin(symbol{p.ImportPath, w}, "mentioned by //go:generate", c.Pos())
						}
					}
				}
			}
		}
	}
	for _, p := range m.order {
		for _, f := range p.Files {
			scan(f, p)
		}
		for _, f := range p.Others {
			scan(f, nil)
		}
	}
	for _, f := range m.readers {
		scan(f, nil)
	}
	return out
}

func identWords(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return !isIdentRune(r) })
}

// checkRename collects every reference to c inside its package and
// reports why the rename would not be safe, or nil.
func (m *Module) checkRename(p *pkg, c *Candidate) *Reason {
	old, nu := c.Sym.Name, c.NewName
	switch {
	case nu == old:
		return &Reason{Why: "has no unexported spelling"}
	case token.Lookup(nu).IsKeyword():
		return &Reason{Why: nu + " is a keyword"}
	case syntax.IsPredeclaredValue(nu) || syntax.IsPredeclaredType(nu):
		return &Reason{Why: nu + " would shadow a predeclared identifier"}
	case nu == "init" || (nu == "main" && p.Name == "main"):
		return &Reason{Why: nu + " is special at package level"}
	case p.names[nu]:
		return &Reason{Why: nu + " is already declared in the package"}
	}
	var edits []edit
	for _, f := range p.Files {
		for _, imp := range f.Syn.Imports {
			if importMayBind(m, imp, nu) {
				return &Reason{Why: nu + " is an import name", At: m.rel(m.fset.Position(imp.Pos))}
			}
		}
		refs, ambiguous := m.references(p, f, old)
		if ambiguous != token.NoPos {
			return &Reason{Why: "appears as a composite literal key of unknown type", At: m.rel(m.fset.Position(ambiguous))}
		}
		for _, id := range refs {
			if f.locals().At(nu, id.Pos()) {
				return &Reason{Why: "a local " + nu + " would capture a reference", At: m.rel(m.fset.Position(id.Pos()))}
			}
			if f.Generated {
				return &Reason{Why: "referenced from a generated file", At: m.rel(m.fset.Position(id.Pos()))}
			}
			edits = append(edits, m.identEdit(f, id, nu))
		}
	}
	c.edits = append(c.edits, edits...)
	return nil
}

// importMayBind reports whether imp can bind name in its file. For a
// package of the module the bound name is known; for anything else the
// package clause is not read, so common spellings of the path's last
// element are all treated as possible.
func importMayBind(m *Module, imp *syntax.Import, name string) bool {
	switch imp.Alias {
	case "_", ".":
		return false
	case "":
	default:
		return imp.Alias == name
	}
	if p := m.pkgs[imp.Path]; p != nil {
		return p.Name == name
	}
	tail := imp.LocalName()
	guesses := []string{tail, strings.TrimPrefix(tail, "go-"), strings.TrimSuffix(tail, "-go"), strings.TrimSuffix(tail, ".go")}
	if i := strings.IndexByte(tail, '.'); i > 0 {
		guesses = append(guesses, tail[:i])
	}
	guesses = append(guesses, strings.ReplaceAll(strings.TrimPrefix(strings.TrimSuffix(tail, "-go"), "go-"), "-", ""))
	for _, g := range guesses {
		if g == name {
			return true
		}
	}
	return false
}

// references lists the identifiers of f that denote p's package-level
// name. A struct literal key spelling the name is a field, not a
// reference; a literal key whose literal type cannot be told apart
// (struct or map) is reported as ambiguous.
func (m *Module) references(p *pkg, f *file, name string) ([]*ast.Ident, token.Pos) {
	if !bytes.Contains(f.Src, []byte(name)) {
		return nil, token.NoPos
	}
	skip := map[*ast.Ident]bool{}
	litTypes := map[*ast.CompositeLit]typeRef{}
	var ambiguous token.Pos
	ast.Inspect(f.ast(), func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			skip[n.Sel] = true
		case *ast.Field:
			for _, id := range n.Names {
				skip[id] = true
			}
		case *ast.FuncDecl:
			skip[n.Name] = true // the declaration itself is edited separately
		case *ast.TypeSpec:
			skip[n.Name] = true
		case *ast.ValueSpec:
			for _, id := range n.Names {
				skip[id] = true
			}
		case *ast.AssignStmt:
			if n.Tok == token.DEFINE {
				for _, e := range n.Lhs {
					if id, ok := e.(*ast.Ident); ok {
						skip[id] = true
					}
				}
			}
		case *ast.RangeStmt:
			if n.Tok == token.DEFINE {
				for _, e := range []ast.Expr{n.Key, n.Value} {
					if id, ok := e.(*ast.Ident); ok {
						skip[id] = true
					}
				}
			}
		case *ast.LabeledStmt:
			skip[n.Label] = true
		case *ast.BranchStmt:
			if n.Label != nil {
				skip[n.Label] = true
			}
		case *ast.ImportSpec:
			if n.Name != nil {
				skip[n.Name] = true
			}
		case *ast.CompositeLit:
			tr, ok := litTypes[n]
			if !ok {
				tr = typeRef{expr: n.Type, pkg: p, file: f}
			}
			under := m.underlying(tr)
			for _, el := range n.Elts {
				kv, isKV := el.(*ast.KeyValueExpr)
				val := el
				if isKV {
					val = kv.Value
					if id, ok := kv.Key.(*ast.Ident); ok {
						switch under.expr.(type) {
						case *ast.StructType:
							skip[id] = true
						case *ast.MapType, *ast.ArrayType:
						default:
							skip[id] = true
							if id.Name == name && ambiguous == token.NoPos && !f.locals().At(name, id.Pos()) {
								ambiguous = id.Pos()
							}
						}
					}
					if mt, ok := under.expr.(*ast.MapType); ok {
						if cl := elided(kv.Key); cl != nil {
							litTypes[cl] = typeRef{expr: mt.Key, pkg: under.pkg, file: under.file}
						}
					}
				}
				if cl := elided(val); cl != nil {
					switch t := under.expr.(type) {
					case *ast.ArrayType:
						litTypes[cl] = typeRef{expr: t.Elt, pkg: under.pkg, file: under.file}
					case *ast.MapType:
						litTypes[cl] = typeRef{expr: t.Value, pkg: under.pkg, file: under.file}
					}
				}
			}
		}
		return true
	})
	var refs []*ast.Ident
	ast.Inspect(f.ast(), func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok || id.Name != name || skip[id] {
			return true
		}
		if f.locals().At(name, id.Pos()) {
			return true
		}
		refs = append(refs, id)
		return true
	})
	return refs, ambiguous
}

// elided returns the composite literal e spells with its type elided
// ({...} or &{...} inside a slice, array or map literal), or nil.
func elided(e ast.Expr) *ast.CompositeLit {
	if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.AND {
		e = u.X
	}
	if cl, ok := e.(*ast.CompositeLit); ok && cl.Type == nil {
		return cl
	}
	return nil
}

// typeRef is a type expression with the context needed to resolve the
// names in it.
type typeRef struct {
	expr ast.Expr
	pkg  *pkg
	file *file // nil when the expression is not at a known position (no locals)
}

// underlying follows named types declared in the module down to their
// type literal. Names it cannot follow (types of other modules, type
// parameters) come back with a nil expr.
func (m *Module) underlying(tr typeRef) typeRef {
	for range 32 {
		switch t := tr.expr.(type) {
		case *ast.ParenExpr:
			tr.expr = t.X
		case *ast.StarExpr:
			tr.expr = t.X
		case *ast.IndexExpr:
			tr.expr = t.X
		case *ast.IndexListExpr:
			tr.expr = t.X
		case *ast.Ident:
			if tr.file != nil {
				if b, ok := tr.file.locals().BindingAt(t.Name, t.Pos()); ok {
					if b.TypeSpec == nil {
						return typeRef{}
					}
					tr.expr = b.TypeSpec.Type
					continue
				}
			}
			ts := tr.pkg.types[t.Name]
			if ts == nil {
				return typeRef{}
			}
			tr = typeRef{expr: ts.Type, pkg: tr.pkg, file: nil}
		case *ast.SelectorExpr:
			x, ok := t.X.(*ast.Ident)
			if !ok || tr.file == nil {
				return typeRef{}
			}
			target := m.importLocals(tr.file)[x.Name]
			if target == nil {
				return typeRef{}
			}
			ts := target.types[t.Sel.Name]
			if ts == nil {
				return typeRef{}
			}
			tr = typeRef{expr: ts.Type, pkg: target, file: nil}
		default:
			return tr
		}
	}
	return typeRef{}
}

func (m *Module) rel(pos token.Position) string {
	if pos.Filename == "" {
		return ""
	}
	name := pos.Filename
	if r, err := filepath.Rel(m.Dir, name); err == nil {
		name = filepath.ToSlash(r)
	}
	if pos.Line == 0 {
		return name
	}
	return fmt.Sprintf("%s:%d:%d", name, pos.Line, pos.Column)
}

// Apply writes the renames of every unexportable candidate and returns
// the files it changed, relative to the module root.
func (p *Plan) Apply() ([]string, error) {
	byFile := map[*file][]edit{}
	for _, c := range p.Candidates {
		if c.Keep != nil {
			continue
		}
		for _, e := range c.edits {
			byFile[e.file] = append(byFile[e.file], e)
		}
	}
	var changed []string
	var errs []error
	for f, edits := range byFile {
		sort.Slice(edits, func(i, j int) bool { return edits[i].off > edits[j].off })
		src := append([]byte{}, f.Src...)
		last := len(src) + 1
		for _, e := range edits {
			if e.off == last {
				continue // the same identifier reached twice
			}
			if e.off+len(e.old) > len(src) || string(src[e.off:e.off+len(e.old)]) != e.old {
				errs = append(errs, fmt.Errorf("%s: offset %d does not hold %s", f.Path, e.off, e.old))
				continue
			}
			src = append(src[:e.off], append([]byte(e.new), src[e.off+len(e.old):]...)...)
			last = e.off
		}
		st, err := os.Stat(f.Path)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if err := os.WriteFile(f.Path, src, st.Mode().Perm()); err != nil {
			errs = append(errs, err)
			continue
		}
		changed = append(changed, p.m.rel(token.Position{Filename: f.Path}))
	}
	sort.Strings(changed)
	return changed, errors.Join(errs...)
}

// Refs reports how many references inside its package the rename edits,
// not counting the declaration and its doc comment.
func (c *Candidate) Refs() int {
	n := 0
	for _, e := range c.edits[1:] {
		if !e.doc {
			n++
		}
	}
	return n
}

func apiExempt(p *pkg) bool {
	if p.Name == "main" {
		return true
	}
	path := "/" + p.ImportPath + "/"
	return strings.Contains(path, "/internal/")
}

// keepAPISurface keeps, until nothing changes, every candidate type the
// exported API of a kept symbol of p mentions by name.
func (m *Module) keepAPISurface(p *pkg, cands []*Candidate) {
	byName := map[string]*Candidate{}
	var work []*Candidate
	for _, c := range cands {
		byName[c.Sym.Name] = c
		if c.Keep != nil {
			work = append(work, c)
		}
	}
	// exported methods of a type are part of its API; index them by
	// receiver type name.
	methods := map[string][]*ast.FuncDecl{}
	for _, f := range p.Files {
		for _, d := range f.ast().Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv != nil && fd.Name.IsExported() && len(fd.Recv.List) == 1 {
				if id, ok := baseTypeExpr(fd.Recv.List[0].Type).(*ast.Ident); ok {
					methods[id.Name] = append(methods[id.Name], fd)
				}
			}
		}
	}
	// the constants of a type keeping its name are its values: an
	// importer that can name the type needs them too.
	consts := map[string][]*Candidate{}
	for _, c := range cands {
		if t, ok := p.enums[c.Sym.Name]; ok && c.Kind == "const" {
			consts[t] = append(consts[t], c)
		}
	}
	for len(work) > 0 {
		c := work[0]
		work = work[1:]
		if c.Kind == "type" {
			for _, k := range consts[c.Sym.Name] {
				if k.Keep == nil {
					k.Keep = &Reason{Why: "a value of " + c.Sym.Name + ", which keeps its name"}
					work = append(work, k)
				}
			}
		}
		for _, e := range apiExprs(c.decl, methods) {
			ast.Inspect(e, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.SelectorExpr:
					return false // another package's name
				case *ast.Field:
					// a struct's unexported fields are not API
					if len(n.Names) > 0 && !n.Names[0].IsExported() && isStructField(e, n) {
						return false
					}
				case *ast.Ident:
					t := byName[n.Name]
					if t == nil || t == c || t.Keep != nil || t.Kind != "type" || c.file.locals().At(n.Name, n.Pos()) {
						return true
					}
					t.Keep = &Reason{Why: "appears in the exported API of " + c.Sym.Name, At: m.rel(m.fset.Position(n.Pos()))}
					work = append(work, t)
				}
				return true
			})
		}
	}
}

// apiExprs returns the parts of a declaration that make up its API.
func apiExprs(decl ast.Node, methods map[string][]*ast.FuncDecl) []ast.Node {
	switch d := decl.(type) {
	case *ast.FuncDecl:
		return []ast.Node{d.Type}
	case *ast.ValueSpec:
		if d.Type != nil {
			return []ast.Node{d.Type}
		}
		var out []ast.Node
		for _, v := range d.Values {
			if cl := elided(v); cl == nil {
				if u, ok := v.(*ast.UnaryExpr); ok && u.Op == token.AND {
					v = u.X
				}
				if cl, ok := v.(*ast.CompositeLit); ok && cl.Type != nil {
					out = append(out, cl.Type)
				}
			}
		}
		return out
	case *ast.TypeSpec:
		out := []ast.Node{d.Type}
		if d.TypeParams != nil {
			out = append(out, d.TypeParams)
		}
		if d.Name.IsExported() {
			for _, fd := range methods[d.Name.Name] {
				out = append(out, fd.Type)
			}
		}
		return out
	}
	return nil
}

// isStructField reports whether fld is a field of a struct type inside
// root (rather than a parameter or interface method).
func isStructField(root ast.Node, fld *ast.Field) bool {
	found := false
	ast.Inspect(root, func(n ast.Node) bool {
		if found {
			return false
		}
		if st, ok := n.(*ast.StructType); ok {
			for _, f := range st.Fields.List {
				if f == fld {
					found = true
					return false
				}
			}
		}
		return true
	})
	return found
}

// ignoreDirective in a declaration's doc or line comment (or in the doc
// of its var/const/type group) makes the tool ignore the declaration, so
// it stays exported; above the package clause it ignores every
// declaration of the file. Use it for API
// meant for importers outside the module, which the tool cannot see.
const ignoreDirective = "//unexport:ignore"

func hasIgnore(cg *ast.CommentGroup) bool {
	if cg == nil {
		return false
	}
	for _, c := range cg.List {
		if strings.HasPrefix(c.Text, ignoreDirective) {
			return true
		}
	}
	return false
}

func fileIgnored(f *file) bool {
	for _, cg := range f.ast().Comments {
		if cg.Pos() > f.ast().Package {
			break
		}
		if hasIgnore(cg) {
			return true
		}
	}
	return false
}

// enumMembers maps each package-level const of p to the package type it
// is a value of, decided from syntax alone so that nothing is evaluated
// and no import is followed. A const belongs to T when
//
//   - it is declared with T: X T = ...
//   - it inherits T in its group: A T = iota; B
//   - its initializer converts to T, also when repeated implicitly:
//     X = T("google"), or X = T(iota); Y
//   - its initializer combines a member of T with untyped operands:
//     C = B + 1, Microsecond = 1000 * Nanosecond
//
// T must be a type declared in p. A type with no member is not an enum.
func enumMembers(p *pkg) map[string]string {
	type entry struct {
		name string
		typ  ast.Expr // declared or inherited type, nil when untyped
		val  ast.Expr // own or inherited initializer, nil when none
	}
	var entries []entry
	for _, f := range p.Files {
		for _, d := range f.ast().Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			var typ ast.Expr
			var vals []ast.Expr
			for _, spec := range gd.Specs {
				vs := spec.(*ast.ValueSpec)
				if vs.Type != nil || len(vs.Values) > 0 {
					typ, vals = vs.Type, vs.Values
				}
				for i, n := range vs.Names {
					e := entry{name: n.Name, typ: typ}
					if i < len(vals) {
						e.val = vals[i]
					}
					entries = append(entries, e)
				}
			}
		}
	}
	isType := func(e ast.Expr) string {
		for {
			pe, ok := e.(*ast.ParenExpr)
			if !ok {
				break
			}
			e = pe.X
		}
		if id, ok := e.(*ast.Ident); ok && p.types[id.Name] != nil {
			return id.Name
		}
		return ""
	}
	out := map[string]string{}
	var typeOf func(e ast.Expr) string
	typeOf = func(e ast.Expr) string {
		switch e := e.(type) {
		case *ast.ParenExpr:
			return typeOf(e.X)
		case *ast.UnaryExpr:
			return typeOf(e.X)
		case *ast.CallExpr:
			if len(e.Args) == 1 {
				return isType(e.Fun)
			}
		case *ast.BinaryExpr:
			switch e.Op {
			case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ, token.LAND, token.LOR:
				return "" // a comparison is an untyped bool
			case token.SHL, token.SHR:
				return typeOf(e.X)
			}
			if t := typeOf(e.X); t != "" {
				return t
			}
			return typeOf(e.Y)
		case *ast.Ident:
			return out[e.Name]
		}
		return ""
	}
	// members found through another member can come later in the
	// source (or in another file), so repeat until nothing changes.
	for changed := true; changed; {
		changed = false
		for _, e := range entries {
			if _, done := out[e.name]; done || e.name == "_" {
				continue
			}
			t := ""
			if e.typ != nil {
				t = isType(e.typ)
			} else if e.val != nil {
				t = typeOf(e.val)
			}
			if t != "" {
				out[e.name] = t
				changed = true
			}
		}
	}
	return out
}

// keepEnums keeps every enum type of p and its exported constants.
func keepEnums(p *pkg, cands []*Candidate) {
	enumTypes := map[string]bool{}
	for _, t := range p.enums {
		enumTypes[t] = true
	}
	for _, c := range cands {
		if c.Keep != nil {
			continue
		}
		switch {
		case c.Kind == "type" && enumTypes[c.Sym.Name]:
			c.Keep = &Reason{Why: "an enum type (-enum)"}
		case c.Kind == "const" && p.enums[c.Sym.Name] != "":
			c.Keep = &Reason{Why: "a value of the enum " + p.enums[c.Sym.Name] + " (-enum)"}
		}
	}
}
