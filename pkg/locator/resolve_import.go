package locator

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/mod/module"
)

// claimKind ranks which module claims an import path when several module
// paths match it at the same length.
type claimKind int

const (
	claimNone claimKind = iota
	claimRequire
	claimReplace
	claimMain // a replace cannot shadow the main module
)

// matchModulePath reports whether importPath is mod or lives under it.
func matchModulePath(mod, importPath string) bool {
	return mod != "" && (importPath == mod || strings.HasPrefix(importPath, mod+"/"))
}

// resolveImport maps importPath to a directory through the module that
// claims it. Module paths claim imports by longest match — the rule the
// toolchain itself uses to pick an owning module. The claimants are the
// main module, each replace's old path, and each required module; ties
// break main > replace > require. Once claimed, resolution goes through
// that module alone: a missing directory is an error, never a silent
// read of another tree. (Before this, a replace on a path longer than —
// or unrelated to — the main module's own prefix could win resolution
// for imports the main module also matches, e.g. a self-replace of the
// parent module shadowing a nested module's own packages.)
func (l *Locator) resolveImport(importPath string, depth int) (string, error) {
	if depth > 8 {
		return "", brokenConfig{fmt.Errorf("import path %q could not be resolved: replace directives form a cycle", importPath)}
	}

	best := ""
	bestClaim := claimNone
	bestReplace := -1
	consider := func(mod string, kind claimKind, repIdx int) {
		if !matchModulePath(mod, importPath) {
			return
		}
		if len(mod) > len(best) || (len(mod) == len(best) && kind > bestClaim) {
			best, bestClaim, bestReplace = mod, kind, repIdx
		}
	}
	consider(l.modulePath, claimMain, -1)
	for i := range l.replaces {
		consider(l.replaces[i].OldPath, claimReplace, i)
	}
	for mod := range l.requires {
		consider(mod, claimRequire, -1)
	}

	switch bestClaim {
	case claimMain:
		relPath := strings.TrimPrefix(importPath, best)
		candidatePath := filepath.Join(l.rootDir, relPath)
		if stat, err := os.Stat(candidatePath); err == nil && stat.IsDir() {
			if nestedRoot, err := findModuleRoot(candidatePath); err == nil && nestedRoot != l.rootDir {
				return "", fmt.Errorf("main module (%q) does not contain package %q: %s belongs to a nested module rooted at %s: %w", l.modulePath, importPath, candidatePath, nestedRoot, ErrNestedModule)
			}
			return candidatePath, nil
		}
		return "", fmt.Errorf("import path %q resolved inside module %q but the directory %s does not exist", importPath, best, candidatePath)

	case claimReplace:
		r := l.replaces[bestReplace]
		remainingPath := strings.TrimPrefix(strings.TrimPrefix(importPath, best), "/")
		if r.IsLocal {
			var localCandidatePath string
			if filepath.IsAbs(r.NewPath) {
				localCandidatePath = filepath.Join(r.NewPath, remainingPath)
			} else {
				localCandidatePath = filepath.Join(l.rootDir, r.NewPath, remainingPath)
			}
			absLocalCandidatePath, err := filepath.Abs(localCandidatePath)
			if err != nil {
				return "", brokenConfig{fmt.Errorf("import path %q resolved through a broken replace directive: %w", importPath, err)}
			}
			if stat, statErr := os.Stat(absLocalCandidatePath); statErr == nil && stat.IsDir() {
				return absLocalCandidatePath, nil
			}
			return "", fmt.Errorf("import path %q resolved through replace %q => %q but the directory %s does not exist", importPath, r.OldPath, r.NewPath, absLocalCandidatePath)
		}
		// Module-to-module replace: re-resolve the mapped path through
		// the same claim logic (the new path may land in this module, in
		// a required module's cache entry, or nowhere).
		newImportPath := r.NewPath
		if remainingPath != "" {
			newImportPath = r.NewPath + "/" + remainingPath
		}
		return l.resolveImport(newImportPath, depth+1)

	case claimRequire:
		if l.goModCache != "" {
			// Path in cache is ${GOMODCACHE}/${module}@${version}/${subpath}
			// Module paths with uppercase letters are encoded.
			if escapedMod, err := module.EscapePath(best); err == nil {
				baseDir := filepath.Join(l.goModCache, escapedMod+"@"+l.requires[best])
				remainingPath := strings.TrimPrefix(importPath, best)
				candidatePath := filepath.Join(baseDir, remainingPath)
				if stat, err := os.Stat(candidatePath); err == nil && stat.IsDir() {
					return candidatePath, nil
				}
				return "", fmt.Errorf("import path %q resolved inside module %q but the directory %s does not exist", importPath, best+"@"+l.requires[best], candidatePath)
			}
		} else if l.goModCacheErr != nil {
			return "", brokenConfig{fmt.Errorf("import path %q resolved inside module %q, but the module cache location could not be determined: %w", importPath, best, l.goModCacheErr)}
		}
	}

	// No module claimed the import — it may be standard library.
	if l.UseGoModuleResolver && l.goRoot != "" {
		candidatePath := filepath.Join(l.goRoot, "src", importPath)
		if stat, err := os.Stat(candidatePath); err == nil && stat.IsDir() {
			return candidatePath, nil
		}
	} else if l.UseGoModuleResolver && l.goRootErr != nil && looksLikeStdlibImport(importPath) {
		return "", brokenConfig{fmt.Errorf("import path %q could not be resolved: standard-library source is unavailable because GOROOT could not be determined: %w", importPath, l.goRootErr)}
	}

	if l.modulePath != "" {
		return "", fmt.Errorf("import path %q could not be resolved. Current module is %q (root: %s)", importPath, l.modulePath, l.rootDir)
	}
	return "", fmt.Errorf("import path %q could not be resolved", importPath)
}
