package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/podhmo/minigo/internal/affected"
)

// moduleGroup is one discovered module and its affected packages; the
// JSON output shape for CI loops that run `go -C <module_dir> test`.
type moduleGroup struct {
	ModuleDir  string   `json:"module_dir"`
	ModulePath string   `json:"module_path"`
	Packages   []string `json:"packages"`
}

// render formats the kept packages. Formats:
//
//	pkg   import paths, one per line (default)
//	space import paths, space-separated on one line (for go test $(...))
//	dir   repo-relative directories, one per line
//	json  [{module_dir, module_path, packages}] grouped per module
func render(d *affected.Detection, format string) ([]byte, error) {
	paths := make([]string, 0, len(d.Packages))
	for _, p := range d.Packages {
		paths = append(paths, p.ImportPath)
	}
	switch format {
	case "pkg":
		if len(paths) == 0 {
			return nil, nil
		}
		return []byte(strings.Join(paths, "\n") + "\n"), nil
	case "space":
		if len(paths) == 0 {
			return nil, nil
		}
		return []byte(strings.Join(paths, " ") + "\n"), nil
	case "dir":
		var dirs []string
		for _, p := range d.Packages {
			rel, err := filepath.Rel(d.Root, p.Dir)
			if err != nil {
				return nil, err
			}
			dirs = append(dirs, rel)
		}
		if len(dirs) == 0 {
			return nil, nil
		}
		return []byte(strings.Join(dirs, "\n") + "\n"), nil
	case "json":
		groups := groupByModule(d)
		if groups == nil {
			// Match the other formats' honesty about an empty set:
			// valid JSON, not the "null" a nil slice marshals to.
			return []byte("[]\n"), nil
		}
		out, err := json.Marshal(groups)
		if err != nil {
			return nil, err
		}
		return append(out, '\n'), nil
	default:
		return nil, fmt.Errorf("unknown -format %q (want pkg|space|dir|json)", format)
	}
}

// groupByModule buckets the kept packages under their owning module,
// with module dirs relative to the scan root.
func groupByModule(d *affected.Detection) []moduleGroup {
	byModule := map[string]*moduleGroup{}
	var order []string
	for _, m := range d.Modules {
		rel, err := filepath.Rel(d.Root, m.Dir)
		if err != nil {
			rel = m.Dir
		}
		byModule[m.Dir] = &moduleGroup{ModuleDir: rel, ModulePath: m.Path}
		order = append(order, m.Dir)
	}
	for _, p := range d.Packages {
		g := byModule[p.ModuleDir]
		g.Packages = append(g.Packages, p.ImportPath)
	}
	var out []moduleGroup
	sort.Strings(order)
	for _, dir := range order {
		g := byModule[dir]
		if len(g.Packages) > 0 {
			out = append(out, *g)
		}
	}
	return out
}
