package vm

import (
	"errors"
	"go/token"

	"github.com/podhmo/minigo/internal/namesuggest"
	"github.com/podhmo/minigo/internal/runtime"
)

// addPackageMemberNames records the member spellings visible in a
// package's declaration index and already-bound globals. Reading the
// index does not initialize the package or materialize members.
func addPackageMemberNames(c *namesuggest.Collector, p *runtime.Package, allNames bool) {
	if p == nil {
		return
	}
	keep := packageNameKeep(p, allNames)
	if p.Globals != nil {
		for _, name := range p.Globals.Names() {
			if keep == nil || keep(name) {
				c.Add(name)
			}
		}
	}
	if p.Index != nil {
		namesuggest.AddKeysWhere(c, runtime.ConcreteIndex(p.Index).Funcs, keep)
		namesuggest.AddKeysWhere(c, runtime.ConcreteIndex(p.Index).Types, keep)
		namesuggest.AddKeysWhere(c, runtime.ConcreteIndex(p.Index).Consts, keep)
		namesuggest.AddKeysWhere(c, runtime.ConcreteIndex(p.Index).Vars, keep)
	}
}

// packageNameKeep applies member visibility and hides the REPL's generated
// step wrappers: following one as a correction re-runs the failed input.
func packageNameKeep(p *runtime.Package, allNames bool) func(string) bool {
	var keep func(string) bool
	if !allNames {
		keep = token.IsExported
	}
	if p.Path != "<repl>" {
		return keep
	}
	return func(name string) bool {
		return !replStepName(name) && (keep == nil || keep(name))
	}
}

func replStepName(name string) bool {
	if len(name) <= len("__step") || name[:len("__step")] != "__step" {
		return false
	}
	for _, r := range name[len("__step"):] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// undefinedGlobalCandidates collects close spellings after the ordinary
// lazy global-resolution ladder missed name. It uses facts already visible
// to that ladder: file imports, package declarations and globals,
// dot-imported packages already materialized, and builtins. Local
// variables cannot participate without compile-time metadata, so they
// intentionally stay outside this error-path-only implementation.
func (v *VM) undefinedGlobalCandidates(f *frame, name string) []string {
	if f == nil || f.fn == nil || f.fn.Pkg == nil {
		return nil
	}
	pkg := f.fn.Pkg
	var importNames namesuggest.Collector
	var c namesuggest.Collector
	if file := fileOf(f, pkg); file != nil {
		for alias := range pkg.Scopes[file] {
			if alias != "_" && alias != "." {
				importNames.Add(alias)
			}
		}
		for _, ref := range pkg.Imports[file] {
			// The failed resolution already probed unnamed and dot imports.
			// Peek keeps candidate collection observational: it must not
			// load a package the ordinary lookup did not load.
			imported, materialized := runtime.PeekImport(ref)
			if ref.Alias == "." {
				if materialized {
					addPackageMemberNames(&c, imported, ref.AllNames)
				}
				continue
			}
			if ref.Alias == "" && materialized && imported != nil {
				importNames.Add(imported.Name)
			}
		}
	}
	addPackageMemberNames(&c, pkg, true)
	if v.H.BuiltinNames != nil {
		c.AddAll(v.H.BuiltinNames())
	}
	// Import qualifiers are useful even for two-letter spellings (fm ->
	// fmt). Other bare names follow gom's noise cutoff at three runes.
	return namesuggest.Merge(importNames.Candidates(name, 0), c.Candidates(name, 3))
}

// filterUndefinedCandidates narrows package-member candidates to the
// visibility of a script member selection. Package.MemberV cannot know
// that visibility because host lookups and go:linkname may legitimately
// use unexported members; its error is fresh for this failed lookup, so
// narrowing it in place is safe.
func filterUndefinedCandidates(err error, exportedOnly bool) error {
	if !exportedOnly || err == nil {
		return err
	}
	var undef *runtime.UndefinedError
	if !errors.As(err, &undef) {
		return err
	}
	out := undef.Candidates[:0]
	for _, name := range undef.Candidates {
		if token.IsExported(name) {
			out = append(out, name)
		}
	}
	undef.Candidates = out
	return err
}
