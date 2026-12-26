package affected

import (
	"bufio"
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Module is a Go module rooted at dir, discovered by its go.mod.
type Module struct {
	Dir  string // absolute directory containing go.mod
	Path string // module path declared in go.mod
	// vendor is the absolute vendor directory, "" when `go mod vendor` did
	// not write one (it always writes modules.txt).
	vendor string
}

// Package is a directory-level package node: a directory's .go files
// (including _test.go files and the external `foo_test` package) share
// one node, matching the granularity of `go test`.
type Package struct {
	ImportPath string
	Dir        string // absolute
	ModuleDir  string // absolute
	Files      []string
	HasTests   bool
	vendored   bool                // below the module's vendor/: propagates impact, never listed
	imports    map[string]struct{} // all imports seen in the directory's files
}

// graph is the repository's internal import graph plus lookups.
type graph struct {
	shared   []*Module // vendor directories of workspaces
	replaced []replacement
	modules  []*Module
	byDir    map[string]*Package   // abs dir -> pkg
	rev      map[string][]*Package // imported path -> importing packages, for any path a file imports
	warnings []string              // non-fatal scan diagnostics (parse errors)
}

// scanRepo walks every Go module under root and builds the reverse
// dependency graph. Each .go file is parsed with parser.ImportsOnly:
// the package clause and import declarations only — no type checking,
// no module resolution, no network.
func scanRepo(root string) (*graph, error) {
	mods, shared, err := findModules(root)
	if err != nil {
		return nil, err
	}
	g := &graph{
		shared:  shared,
		modules: mods,
		byDir:   map[string]*Package{},
		rev:     map[string][]*Package{},
	}
	for _, m := range mods {
		if err := scanModule(g, m); err != nil {
			return nil, err
		}
		if m.vendor != "" {
			if err := scanVendor(g, m); err != nil {
				return nil, err
			}
		}
	}

	for _, m := range shared {
		if err := scanVendor(g, m); err != nil {
			return nil, err
		}
	}

	// Record who imports each path. Paths without a package node stay in:
	// they find the importers of a deleted package.
	if g.replaced, err = findReplacements(root, mods); err != nil {
		return nil, err
	}
	for _, p := range g.byDir {
		for imp := range p.imports {
			g.rev[imp] = append(g.rev[imp], p)
			for _, r := range g.replaced {
				if rest, ok := cutPath(imp, r.path); ok {
					if to, _, _, ok := g.importPathOf(filepath.Join(r.dir, filepath.FromSlash(rest))); ok && to != imp {
						g.rev[to] = append(g.rev[to], p)
					}
				}
			}
		}
	}
	return g, nil
}

// importPathOf returns the import path of a package in dir and the module
// it belongs to, whether or not dir still exists. ok is false for a
// directory outside the scanned modules or below one the walk skips.
func (g *graph) importPathOf(dir string) (path string, m *Module, vendored, ok bool) {
	for _, m := range g.shared {
		if r, inside := relInside(m.vendor, dir); inside {
			return filepath.ToSlash(r), m, true, r != "." && !skipped(r)
		}
	}
	for _, m := range g.modules { // deepest first
		rel, inside := relInside(m.Dir, dir)
		if !inside {
			continue
		}
		if m.vendor != "" {
			if r, inside := relInside(m.vendor, dir); inside {
				return filepath.ToSlash(r), m, true, r != "." && !skipped(r)
			}
		}
		if rel == "." {
			return m.Path, m, false, true
		}
		return m.Path + "/" + filepath.ToSlash(rel), m, false, !skipped(rel)
	}
	return "", nil, false, false
}

// relInside returns dir relative to base, and false when dir is not base
// or below it.
func relInside(base, dir string) (string, bool) {
	rel, err := filepath.Rel(base, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

// skipped reports whether the walk skips a directory on the relative path rel.
func skipped(rel string) bool {
	for _, seg := range strings.Split(rel, string(filepath.Separator)) {
		if seg != "." && skipDir(seg) {
			return true
		}
	}
	return false
}

// findModules returns every go.mod under root, skipping directories the
// go tool ignores plus vendor/. shared has one entry for each directory that
// `go work vendor` wrote: it serves every module of the workspace, so its
// module directory is empty.
func findModules(root string) (mods, shared []*Module, err error) {
	vendorIn := func(dir string) string {
		vendor := filepath.Join(dir, "vendor")
		if info, err := os.Stat(filepath.Join(vendor, "modules.txt")); err == nil && !info.IsDir() {
			return vendor
		}
		return ""
	}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && skipDir(d.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if d.Name() == "go.work" {
			if vendor := vendorIn(filepath.Dir(path)); vendor != "" {
				shared = append(shared, &Module{vendor: vendor})
			}
		}
		if d.Name() == "go.mod" {
			mp, err := modulePathOf(path)
			if err != nil {
				return err
			}
			dir := filepath.Dir(path)
			mods = append(mods, &Module{Dir: dir, Path: mp, vendor: vendorIn(dir)})
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	for _, m := range mods {
		for _, s := range shared {
			if m.vendor == s.vendor {
				m.vendor = "" // the module at the workspace's root shares it
			}
		}
	}
	// Deepest modules first so callers can match the nearest enclosing one.
	sort.Slice(mods, func(i, j int) bool { return len(mods[i].Dir) > len(mods[j].Dir) })
	return mods, shared, nil
}

// modulePathOf reads the `module <path>` directive from a go.mod file.
// The directive takes exactly one path — bare or double-quoted — or the
// block form, which `go mod edit` accepts only when '(' ends the line:
//
//	module (
//		example.com/m
//	)
//
// Anything else — extra arguments, a backquoted path, an unterminated
// quote or block — aborts naming the file: a misread module path
// corrupts every import lookup downstream, silently.
func modulePathOf(goModPath string) (string, error) {
	src, err := os.ReadFile(goModPath)
	if err != nil {
		return "", err
	}
	return parseModulePath(goModPath, src)
}

// parseModulePath is modulePathOf for the content of the file.
func parseModulePath(goModPath string, src []byte) (string, error) {
	sc := bufio.NewScanner(bytes.NewReader(src))
	var args []string
	inBlock := false
	for sc.Scan() {
		toks := modTokens(cutComment(sc.Text()))
		if inBlock {
			for i, t := range toks {
				switch {
				case t == "(":
					return "", fmt.Errorf("%s: usage: module module/path", goModPath)
				case t == ")":
					if i != len(toks)-1 {
						return "", fmt.Errorf("%s: usage: module module/path", goModPath)
					}
					return modulePathFromArgs(goModPath, args)
				default:
					args = append(args, t)
				}
			}
			continue
		}
		if len(toks) == 0 || toks[0] != "module" {
			continue
		}
		rest := toks[1:]
		if len(rest) > 0 && rest[0] == "(" {
			// Block form: '(' must end the line; the path follows on
			// later lines until ')'. `go mod edit` rejects a
			// single-line `module ( path )` — match it.
			if len(rest) != 1 {
				return "", fmt.Errorf("%s: usage: module module/path", goModPath)
			}
			inBlock = true
			continue
		}
		return modulePathFromArgs(goModPath, rest)
	}
	if err := sc.Err(); err != nil {
		return "", fmt.Errorf("%s: %w", goModPath, err)
	}
	if inBlock {
		return "", fmt.Errorf("%s: unterminated module block", goModPath)
	}
	return "", fmt.Errorf("%s: no module directive", goModPath)
}

// modulePathFromArgs validates the module directive's argument list —
// exactly one path — and decodes it. Bare and double-quoted paths are
// the forms `go mod edit` accepts.
func modulePathFromArgs(goModPath string, args []string) (string, error) {
	if len(args) != 1 {
		return "", fmt.Errorf("%s: usage: module module/path", goModPath)
	}
	s := args[0]
	switch {
	case strings.HasPrefix(s, `"`):
		p, err := strconv.Unquote(s)
		if err != nil {
			return "", fmt.Errorf("%s: %w", goModPath, err)
		}
		return p, nil
	case strings.ContainsAny(s, "\"`"):
		return "", fmt.Errorf("%s: usage: module module/path", goModPath)
	default:
		return s, nil
	}
}

// modTokens splits one go.mod line into tokens: '(' and ')' are always
// their own tokens, and a quoted string stays one token (unterminated,
// it runs to end of line and validation rejects it downstream). The
// line reaches here already comment-stripped.
func modTokens(s string) []string {
	var toks []string
	for i := 0; i < len(s); {
		switch c := s[i]; {
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case c == '(' || c == ')':
			toks = append(toks, s[i:i+1])
			i++
		case c == '"' || c == '`':
			j := i + 1
			for ; j < len(s); j++ {
				if c == '"' && s[j] == '\\' {
					j++
					continue
				}
				if s[j] == c {
					break
				}
			}
			j = min(j+1, len(s)) // include the closing quote; an escape may end the line
			toks = append(toks, s[i:j])
			i = j
		default:
			j := i
			for j < len(s) && s[j] != ' ' && s[j] != '\t' && s[j] != '\r' &&
				s[j] != '(' && s[j] != ')' {
				j++
			}
			toks = append(toks, s[i:j])
			i = j
		}
	}
	return toks
}

// cutComment drops a `//` line comment that is not inside double quotes.
func cutComment(s string) string {
	inQuotes := false
	for i := 0; i+1 < len(s); i++ {
		switch s[i] {
		case '"':
			inQuotes = !inQuotes
		case '/':
			if !inQuotes && s[i+1] == '/' {
				return s[:i]
			}
		}
	}
	return s
}

// scanModule walks one module's directory and parses every .go file.
// Subdirectories containing their own go.mod are skipped — they belong
// to a nested module that gets its own walk.
func scanModule(g *graph, m *Module) error {
	return filepath.WalkDir(m.Dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != m.Dir {
				if skipDir(d.Name()) {
					return fs.SkipDir
				}
				// A nested module's files are not part of this module.
				// The go.mod must be a file — a subdirectory named
				// go.mod does not declare a module.
				if info, err := os.Stat(filepath.Join(path, "go.mod")); err == nil && !info.IsDir() {
					return fs.SkipDir
				}
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		return addFile(g, m, path)
	})
}

// scanVendor adds the packages below the module's vendor directory. A
// dependency update often changes only a package that the module imports
// indirectly, and these nodes connect it to the module's own packages.
func scanVendor(g *graph, m *Module) error {
	return filepath.WalkDir(m.vendor, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != m.vendor && skipDir(d.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || filepath.Dir(path) == m.vendor {
			return nil
		}
		return addFile(g, m, path)
	})
}

// addFile parses one .go file for its imports and merges it into its
// directory's package node. A parse failure still keeps whatever imports
// were recovered (ImportsOnly only reads the header, so failures live in
// the package/import declarations) and records a warning — silently
// dropping the file would silently drop test coverage.
func addFile(g *graph, m *Module, path string) error {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
	if err != nil {
		g.warnings = append(g.warnings, fmt.Sprintf("%s: parse error (%v); imports may be incomplete", path, err))
		if f == nil {
			return nil
		}
	}
	dir := filepath.Dir(path)
	p, ok := g.byDir[dir]
	if !ok {
		imp, _, vendored, _ := g.importPathOf(dir)
		p = &Package{
			ImportPath: imp,
			vendored:   vendored,
			Dir:        dir,
			ModuleDir:  m.Dir,
			imports:    map[string]struct{}{},
		}
		g.byDir[dir] = p
	}
	p.Files = append(p.Files, path)
	if strings.HasSuffix(path, "_test.go") {
		p.HasTests = true
	}
	mergeImports(g, p, path, f)
	return nil
}

// mergeImports unions a parsed file's imports into the package's set —
// test-file imports included, so test-only dependencies create edges.
// The literal is decoded with strconv.Unquote so backquoted raw strings
// and escapes resolve to the path the compiler sees; a literal that does
// not decode is kept verbatim with a warning — keeping it can only widen
// the affected set, while dropping it could silently drop coverage.
func mergeImports(g *graph, p *Package, path string, f *ast.File) {
	for _, imp := range f.Imports {
		ip, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			g.warnings = append(g.warnings, fmt.Sprintf("%s: malformed import literal %s (%v)", path, imp.Path.Value, err))
			ip = strings.Trim(imp.Path.Value, `"`)
		}
		p.imports[ip] = struct{}{}
	}
}

// skipDir reports whether a directory name is one the go tool ignores
// (or vendored dependencies): testdata, hidden, underscore-prefixed.
func skipDir(name string) bool {
	return name == "vendor" || name == "testdata" ||
		strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}
