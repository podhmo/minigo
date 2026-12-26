package affected

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Selection tells which packages to test after a change to any kind of
// file, not only to .go files as in [Detect].
type Selection struct {
	Warnings []string

	graph    *graph
	affected map[*Package]bool
}

// Select reads the packages below root and marks those that the changed
// paths affect. Paths are relative to root or absolute, and may name files
// that no longer exist. root must have its symlinks resolved.
//
//   - A source file affects its package and the importers of that package,
//     directly or not. A deleted package affects its importers.
//   - go.mod affects every package of its module, and go.work every package.
//     go.sum affects nothing: it does not choose versions.
//   - Any other file affects the nearest package at or above its directory,
//     because a test runs in the directory of its package. It affects the
//     importers too when the package imports embed.
//   - A directory, which is how git names a submodule, affects every package
//     below it.
func Select(root string, changed []string) (*Selection, error) {
	g, err := scanRepo(root)
	if err != nil {
		return nil, err
	}
	s := &Selection{Warnings: g.warnings, graph: g, affected: map[*Package]bool{}}
	var seeds []*Package
	for _, f := range changed {
		if !filepath.IsAbs(f) {
			f = filepath.Join(root, f)
		}
		seeds = append(seeds, s.seeds(filepath.Clean(f))...)
	}
	for _, p := range bfs(g, seeds) {
		s.affected[p] = true
	}
	return s, nil
}

// Skip reports whether the change leaves the package in dir alone. It is
// false for a directory that Select did not read, such as one below testdata.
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
		if slices.ContainsFunc(g.modules, func(m *Module) bool { return m.Dir == dir }) {
			var out []*Package
			for _, p := range g.byDir {
				if p.ModuleDir == dir {
					out = append(out, p)
				}
			}
			return out
		}
		if _, err := os.Lstat(abs); os.IsNotExist(err) {
			// the packages of a deleted module belong to the module above
			return g.packagesBelow(dir)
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
