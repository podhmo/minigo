package affected

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Selection tells which packages to test after a change to any kind of
// file, not only to .go files as in [Detect].
type Selection struct {
	Warnings []string

	graph    *graph
	root     string
	before   func(string) ([]byte, error)
	affected map[*Package]bool
	embeds   map[*Package][]string // patterns of the packages looked at
}

// Select reads the packages below root and marks those that the changed
// paths affect. Paths are relative to root or absolute, and may name files
// that no longer exist. root must have its symlinks resolved. before returns
// the content that a path relative to root had before the change, or an error
// that is [fs.ErrNotExist] when there was none.
//
//   - A source file affects its package and the importers of that package,
//     directly or not. A deleted package affects its importers.
//   - go.mod affects every package of its module, and go.work every package.
//     One that was added, deleted or that names another module also affects
//     those that import the packages by their former paths. go.sum affects nothing: it does not choose versions.
//   - Any other file affects the nearest package at or above its directory,
//     because a test runs in the directory of its package. It affects the
//     importers too when the package imports embed.
//   - A file of any kind affects the packages that embed it.
//   - A directory, which is how git names a submodule, affects every package
//     below it.
func Select(root string, changed []string, before func(string) ([]byte, error)) (*Selection, error) {
	g, err := scanRepo(root)
	if err != nil {
		return nil, err
	}
	s := &Selection{
		Warnings: g.warnings, graph: g, root: root, before: before,
		affected: map[*Package]bool{}, embeds: map[*Package][]string{},
	}
	var seeds []*Package
	for _, f := range changed {
		if !filepath.IsAbs(f) {
			f = filepath.Join(root, f)
		}
		f = filepath.Clean(f)
		seeds = append(seeds, s.seeds(f)...)
		seeds = append(seeds, s.embedders(f)...)
		seeds = append(seeds, s.unscannedReplacement(f)...)
	}
	for _, p := range bfs(g, seeds) {
		s.affected[p] = true
	}
	return s, nil
}

// Skip reports whether the change leaves the package in dir alone. It is
// false for a directory that Select did not read, such as one below testdata
// or outside a module.
func (s *Selection) Skip(dir string) bool {
	p, known := s.graph.byDir[dir]
	return known && !s.affected[p]
}

// seeds returns the packages whose importers are affected too. A package
// that is affected alone is marked here.
func (s *Selection) seeds(abs string) []*Package {
	g := s.graph
	dir, base := filepath.Split(abs)
	dir = filepath.Clean(dir)
	if info, err := os.Lstat(abs); err == nil && info.IsDir() {
		return g.packagesBelow(abs)
	}
	switch base {
	case "go.sum", "go.work.sum":
		return nil
	case "go.work":
		return g.packagesBelow(dir)
	case "go.mod":
		if rel, ok := relInside(s.root, dir); ok && !skipped(rel) {
			return s.moduleSeeds(abs)
		}
	}
	if isSource(base) {
		if p := g.byDir[dir]; p != nil {
			return []*Package{p}
		}
		if path, m, vendored, ok := g.importPathOf(dir); ok && strings.HasSuffix(base, ".go") {
			return g.importers(path, m.Dir, vendored)
		}
	}
	for d := dir; ; d = filepath.Dir(d) {
		if p := g.byDir[d]; p != nil {
			if _, ok := p.imports["embed"]; ok {
				return []*Package{p}
			}
			s.affected[p] = true
			return nil
		}
		if d == filepath.Dir(d) || slices.ContainsFunc(g.modules, func(m *Module) bool { return m.Dir == d }) {
			return nil
		}
	}
}

// moduleSeeds returns the seeds for a changed go.mod: the packages of the
// module and, when its packages had other import paths before, those that
// import them so.
func (s *Selection) moduleSeeds(abs string) []*Package {
	g, dir := s.graph, filepath.Dir(abs)
	now := ""
	above := "" // what the module above calls dir
	for _, m := range g.modules {
		if m.Dir == dir {
			now = m.Path
		} else if rel, ok := relInside(m.Dir, dir); ok {
			above = m.Path + "/" + filepath.ToSlash(rel)
			break // deepest first
		}
	}
	rel, _ := filepath.Rel(s.root, abs)
	former := above
	switch src, err := s.before(rel); {
	case err == nil:
		if former, err = parseModulePath(abs, src); err != nil {
			return g.packagesBelow(s.root)
		}
	case !errors.Is(err, fs.ErrNotExist):
		return g.packagesBelow(s.root)
	}
	if former == now {
		var out []*Package
		for _, p := range g.byDir {
			if p.ModuleDir == dir {
				out = append(out, p)
			}
		}
		return out
	}
	return append(g.packagesBelow(dir), g.importersBelow(former)...)
}

// importersBelow returns the packages that import path or a path below it.
func (g *graph) importersBelow(path string) []*Package {
	var out []*Package
	for imp, ps := range g.rev {
		if _, ok := cutPath(imp, path); ok {
			out = append(out, ps...)
		}
	}
	return out
}

// embedders returns the packages with a //go:embed that takes in the file.
// Embedding stops at a module's directory but not at other packages.
func (s *Selection) embedders(abs string) []*Package {
	var out []*Package
	info, err := os.Lstat(abs)
	isDir := err == nil && info.IsDir()
	for d := filepath.Dir(abs); ; d = filepath.Dir(d) {
		if p := s.graph.byDir[d]; p != nil {
			if _, ok := p.imports["embed"]; ok {
				rel, _ := filepath.Rel(d, abs)
				if isDir || slices.ContainsFunc(s.embedPatterns(p), func(pat string) bool { return embedMatches(pat, filepath.ToSlash(rel)) }) {
					out = append(out, p)
				}
			}
		}
		if d == filepath.Dir(d) || slices.ContainsFunc(s.graph.modules, func(m *Module) bool { return m.Dir == d }) {
			return out
		}
	}
}

// embedPatterns reads the patterns of the package's //go:embed lines. "*"
// stands for what it cannot read.
func (s *Selection) embedPatterns(p *Package) []string {
	pats, done := s.embeds[p]
	if done {
		return pats
	}
	for _, f := range p.Files {
		src, err := os.ReadFile(f)
		if err != nil {
			pats = append(pats, "*")
			continue
		}
		for line := range strings.Lines(string(src)) {
			args, ok := strings.CutPrefix(strings.TrimSpace(line), "//go:embed")
			switch {
			case !ok:
			case strings.ContainsAny(args, "\"`"):
				pats = append(pats, "*")
			default:
				pats = append(pats, strings.Fields(args)...)
			}
		}
	}
	s.embeds[p] = pats
	return pats
}

// embedMatches reports whether the pattern matches rel or a directory above it.
func embedMatches(pat, rel string) bool {
	pat = strings.TrimPrefix(pat, "all:")
	for ; rel != "."; rel = path.Dir(rel) {
		if ok, err := path.Match(pat, rel); ok || err != nil {
			return true
		}
	}
	return false
}

// unscannedReplacement returns the importers of a local replacement that holds
// the file, when the scan skips its directory (testdata and the like).
func (s *Selection) unscannedReplacement(abs string) []*Package {
	var out []*Package
	for _, r := range s.graph.replaced {
		if _, ok := relInside(r.dir, abs); !ok {
			continue
		}
		if rel, ok := relInside(s.root, r.dir); ok && skipped(rel) {
			out = append(out, s.graph.importersBelow(r.path)...)
		}
	}
	return out
}

// packagesBelow returns the packages at or below dir.
func (g *graph) packagesBelow(dir string) []*Package {
	var out []*Package
	for _, p := range g.byDir {
		if _, ok := relInside(dir, p.Dir); ok {
			out = append(out, p)
		}
	}
	return out
}

// isSource reports whether the go command compiles a file of this name.
func isSource(base string) bool {
	return slices.Contains([]string{
		".go", ".s", ".S", ".sx", ".c", ".cc", ".cpp", ".cxx", ".m", ".h", ".hh", ".hpp", ".hxx",
		".f", ".F", ".for", ".f90", ".swig", ".swigcxx", ".syso",
	}, filepath.Ext(base))
}
