// Package affected finds the packages of a repository that a set of changed
// files affects: those that hold a changed file, and those that import them,
// directly or not. It reads package clauses and imports only, without the go
// command, module resolution or the network.
package affected

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Options controls detection and output filtering.
type Options struct {
	IncludeUntested bool
	Exclude         []*regexp.Regexp
	// OnUnresolvedAll reports every package when at least one input
	// cannot be resolved — the conservative answer for CI, where an
	// empty result looks like "nothing to test".
	OnUnresolvedAll bool
}

// Stats reports scan cost for -verbose.
type Stats struct {
	Modules int
	Files   int
	Edges   int // imports whose target was scanned
	Elapsed time.Duration
}

// Detection is the outcome of one run: the affected packages after
// filtering plus diagnostics.
type Detection struct {
	Root     string
	Modules  []*Module
	Packages []*Package
	Dropped  []*Package // affected but filtered out (kept for -verbose)
	Warnings []string
	Stats    Stats

	graph *graph
}

// Detect resolves changed .go files to packages, walks reverse
// dependencies, and applies output filters.
func Detect(root string, changed []string, o Options) (*Detection, error) {
	start := time.Now()
	g, err := scanRepo(root)
	if err != nil {
		return nil, err
	}
	d := &Detection{graph: g, Root: root, Modules: g.modules, Warnings: g.warnings}
	d.Stats.Modules = len(g.modules)
	if d.Stats.Modules == 0 {
		return nil, fmt.Errorf("%s: no go.mod found", root)
	}
	for _, p := range g.byDir {
		d.Stats.Files += len(p.Files)
	}
	for _, p := range g.byDir {
		d.Stats.Edges += len(g.importers(p.ImportPath, p.ModuleDir, p.vendored))
	}

	seeds, unresolved := d.resolveChanged(changed, o.OnUnresolvedAll)
	var affected []*Package
	if o.OnUnresolvedAll && len(unresolved) > 0 {
		d.Warnings = append(d.Warnings, fmt.Sprintf("%d input(s) did not resolve to a scanned package; listing every package", len(unresolved)))
		for _, p := range g.byDir {
			affected = append(affected, p)
		}
	} else {
		affected = bfs(g, seeds)
	}
	d.Packages, d.Dropped = filterAffected(affected, o)
	d.Stats.Elapsed = time.Since(start)
	return d, nil
}

// resolveChanged maps changed file paths to their package nodes.
// Non-.go inputs are ignored; .go files whose directory is not in the
// graph (deleted trees, testdata, files outside the modules) produce a
// warning — a silently dropped file would silently drop test coverage.
// When such a directory held a package, the packages that still import it
// are the seeds: they no longer build.
// Inputs that clearly are not files at all (directories, Windows-style
// `\` separators pointing at nothing) warn too: they claim a package
// the tool cannot see.
//
// The second return value lists the inputs that produced no package —
// with strict=true (the -on-unresolved=all fallback) that includes
// every silent case: non-.go inputs, and .go paths that do not exist
// (a missing file can no longer be resolved through its directory,
// because an unverifiable path is indistinguishable from a typo).
func (d *Detection) resolveChanged(changed []string, strict bool) (seeds []*Package, unresolved []string) {
	seen := map[*Package]bool{}
	seed := func(ps ...*Package) {
		for _, p := range ps {
			if !seen[p] {
				seen[p] = true
				seeds = append(seeds, p)
			}
		}
	}
	for _, f := range changed {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		abs := f
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(d.Root, f)
		}
		abs = filepath.Clean(abs)
		info, statErr := os.Stat(abs)
		if statErr == nil && info.IsDir() {
			d.Warnings = append(d.Warnings, fmt.Sprintf("%s: is a directory, not a .go file (skipped)", f))
			unresolved = append(unresolved, f)
			continue
		}
		// A '\' in a path that does not exist is almost certainly a
		// Windows separator; a real file may legitimately contain one.
		if statErr != nil && filepath.Separator != '\\' && strings.ContainsRune(f, '\\') {
			d.Warnings = append(d.Warnings, fmt.Sprintf("%s: contains '\\'; pass '/'-separated paths on this platform (skipped)", f))
			unresolved = append(unresolved, f)
			continue
		}
		if !strict && os.IsNotExist(statErr) && filepath.Base(abs) == "go.mod" && !skipped(relDisplay(d.Root, filepath.Dir(abs))) {
			// Nothing here tells the import paths its packages had.
			d.Warnings = append(d.Warnings, fmt.Sprintf("%s: the module was deleted; selecting every package", f))
			seed(d.graph.packagesBelow(d.Root)...)
			continue
		}
		if !strings.HasSuffix(f, ".go") {
			if strict {
				d.Warnings = append(d.Warnings, fmt.Sprintf("%s: not a .go file (skipped)", f))
			}
			unresolved = append(unresolved, f)
			continue
		}
		if statErr != nil && strict {
			// A deleted file normally resolves through its directory,
			// but a missing path is indistinguishable from a typo —
			// under the fallback it must not silently pick a package.
			d.Warnings = append(d.Warnings, fmt.Sprintf("%s: does not exist (skipped)", f))
			unresolved = append(unresolved, f)
			continue
		}
		p, ok := d.graph.byDir[filepath.Dir(abs)]
		if !ok {
			if gone := d.importersOfGone(abs); len(gone) > 0 {
				d.Warnings = append(d.Warnings, fmt.Sprintf("%s: %s; selecting the %d package(s) that still import it", f, d.whyNotInGraph(abs), len(gone)))
				seed(gone...)
				continue
			}
			d.Warnings = append(d.Warnings, fmt.Sprintf("%s: %s (skipped)", f, d.whyNotInGraph(abs)))
			unresolved = append(unresolved, f)
			continue
		}
		seed(p)
	}
	return seeds, unresolved
}

// importersOfGone returns the packages that import the package a deleted
// file belonged to. The directory itself may remain, with a README or
// testdata in it.
func (d *Detection) importersOfGone(abs string) []*Package {
	path, m, vendored, ok := d.graph.importPathOf(filepath.Dir(abs))
	if !ok {
		return nil
	}
	return d.graph.importers(path, m.Dir, vendored)
}

// whyNotInGraph explains why an input's directory produced no package
// node: the same failure has different fixes depending on whether the
// path escaped -root, the directory is gone, or the walk skipped it.
func (d *Detection) whyNotInGraph(abs string) string {
	if abs != d.Root && !strings.HasPrefix(abs, d.Root+string(filepath.Separator)) {
		return "outside -root"
	}
	dir := filepath.Dir(abs)
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return fmt.Sprintf("directory %s does not exist", relDisplay(d.Root, dir))
	}
	// The directory exists but produced no package node: either the walk
	// skipped it by convention or it holds no .go files.
	rel := relDisplay(d.Root, dir)
	if _, _, _, ok := d.graph.importPathOf(dir); !ok && skipped(rel) {
		return fmt.Sprintf("directory %s is skipped by the walk", rel)
	}
	if entries, err := os.ReadDir(dir); err == nil {
		hasGo := false
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".go") {
				hasGo = true
				break
			}
		}
		if !hasGo {
			return fmt.Sprintf("directory %s has no .go files", rel)
		}
	}
	return "not in scanned graph"
}

// relDisplay renders dir relative to root for messages, keeping the
// absolute path when it does not lie underneath.
func relDisplay(root, dir string) string {
	if rel, err := filepath.Rel(root, dir); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return rel
	}
	return dir
}

// importers returns the packages that import path. A vendored package is
// only visible to the module that vendors it, moduleDir, or to every module
// when a workspace vendors it and moduleDir is empty.
func (g *graph) importers(path, moduleDir string, vendored bool) []*Package {
	all := g.rev[path]
	if !vendored || moduleDir == "" {
		return all
	}
	var out []*Package
	for _, p := range all {
		if p.ModuleDir == moduleDir {
			out = append(out, p)
		}
	}
	return out
}

// bfs walks reverse-dependency edges from the seed packages and returns
// every affected package. Traversal passes through untested packages —
// a changed leaf still reaches tested dependents through them.
func bfs(g *graph, seeds []*Package) []*Package {
	seen := map[*Package]bool{}
	var queue []*Package
	for _, s := range seeds {
		if !seen[s] {
			seen[s] = true
			queue = append(queue, s)
		}
	}
	var out []*Package
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		out = append(out, p)
		for _, parent := range g.importers(p.ImportPath, p.ModuleDir, p.vendored) {
			if !seen[parent] {
				seen[parent] = true
				queue = append(queue, parent)
			}
		}
	}
	return out
}

// filterAffected drops untested packages (unless IncludeUntested) and
// excluded import paths. Filtering is output-only: it happens after the
// BFS, so excluded packages still propagate impact to their dependents.
// Vendored packages are in neither list.
func filterAffected(affected []*Package, o Options) (kept, dropped []*Package) {
	for _, p := range affected {
		switch {
		case p.vendored:
		case !o.IncludeUntested && !p.HasTests:
			dropped = append(dropped, p)
		case excluded(o.Exclude, p.ImportPath):
			dropped = append(dropped, p)
		default:
			kept = append(kept, p)
		}
	}
	sort.Slice(kept, func(i, j int) bool { return kept[i].ImportPath < kept[j].ImportPath })
	sort.Slice(dropped, func(i, j int) bool { return dropped[i].ImportPath < dropped[j].ImportPath })
	return kept, dropped
}

func excluded(res []*regexp.Regexp, path string) bool {
	for _, re := range res {
		if re.MatchString(path) {
			return true
		}
	}
	return false
}
