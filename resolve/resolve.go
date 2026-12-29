// Package resolve maps import paths and directories to a package's
// directory and build file list, without resolving the package's own
// imports.
//
// Start with [NewGoScanResolver]. A [Resolver] locates a package either
// by import path (Locate) or by directory (LocateDir), the latter for an
// entry package that need not have an import path. [BuildConfig] picks
// the target platform and build tags, and its AllowedRoots field limits
// which directories may be handed out.
package resolve

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/podhmo/minigo/pkg/locator"
)

// BuildConfig selects which files belong to a package build and which
// directories a [Resolver] may enter. The zero value targets the host
// platform with no extra tags and no directory restriction.
type BuildConfig struct {
	GOOS   string
	GOARCH string
	Tags   []string

	// AllowedRoots, when non-empty, restricts which directories a Resolver
	// may hand out: a located package directory must live inside one of the
	// roots (or be the root itself).
	AllowedRoots []string
	pinnedRoots  []string
}

// Context returns the go/build context that decides which files belong to
// a build. Besides cfg.Tags it satisfies the purego tag, by which packages
// such as crypto/... replace their assembly with Go code: the interpreter
// cannot run assembly. codec.safe is what github.com/ugorji/go/codec calls
// its purego.
func (cfg BuildConfig) Context() build.Context {
	ctx := build.Default
	if cfg.GOOS != "" {
		ctx.GOOS = cfg.GOOS
	}
	if cfg.GOARCH != "" {
		ctx.GOARCH = cfg.GOARCH
	}
	ctx.BuildTags = append(append(slices.Clone(ctx.BuildTags), "purego", "codec.safe"), cfg.Tags...)
	return ctx
}

// DirContext is [BuildConfig.Context] for the package in dir. A package whose
// assembly the purego tag does not leave out gets the older names for the same
// request too, noasm and appengine.
func (cfg BuildConfig) DirContext(dir string) build.Context {
	ctx := cfg.Context()
	names, _ := filepath.Glob(filepath.Join(dir, "*.s"))
	for _, name := range names {
		if ok, err := ctx.MatchFile(dir, filepath.Base(name)); err == nil && ok && !strings.HasPrefix(dir, ctx.GOROOT) {
			ctx.BuildTags = append(ctx.BuildTags, "noasm", "appengine")
			break
		}
	}
	return ctx
}

// PinAllowedRoots returns a configuration whose trusted paths are fixed
// now. A later rename or symlink replacement must not grant access to a
// new destination. Unresolvable roots grant nothing, even if all fail.
func (cfg BuildConfig) PinAllowedRoots() BuildConfig {
	if len(cfg.AllowedRoots) == 0 {
		cfg.pinnedRoots = nil
		return cfg
	}
	cfg.AllowedRoots = append([]string(nil), cfg.AllowedRoots...)
	cfg.pinnedRoots = make([]string, 0, len(cfg.AllowedRoots))
	for _, root := range cfg.AllowedRoots {
		if r, err := resolveSymlinkNearest(root); err == nil {
			info, statErr := os.Stat(root)
			if statErr == nil && !info.IsDir() {
				continue
			}
			if statErr != nil && !os.IsNotExist(statErr) {
				continue
			}
			cfg.pinnedRoots = append(cfg.pinnedRoots, r)
		}
	}
	return cfg
}

func (cfg BuildConfig) pinned() BuildConfig {
	if cfg.pinnedRoots == nil {
		return cfg.PinAllowedRoots()
	}
	return cfg
}

// CheckDir reports an error when dir lies outside every AllowedRoots
// entry. An empty allowlist is unrestricted. The candidate is resolved
// on each call, using its nearest existing ancestor if necessary.
// Roots are resolved once when pinned, otherwise per call.
func (cfg BuildConfig) CheckDir(dir string) error {
	if len(cfg.AllowedRoots) == 0 {
		return nil
	}
	abs, err := resolveSymlinkNearest(dir)
	if err != nil {
		return err
	}
	for _, r := range cfg.pinned().pinnedRoots {
		if abs == r || strings.HasPrefix(abs, r+string(filepath.Separator)) {
			return nil
		}
	}
	return fmt.Errorf("directory %s is outside the allowed roots", abs)
}

// CheckPath is [BuildConfig.CheckDir] for a path that may name a file,
// such as a write target.
func (cfg BuildConfig) CheckPath(path string) error {
	return cfg.CheckDir(path)
}

// PackageMeta is a package's name and file list, read before any file is
// fully parsed.
type PackageMeta struct {
	ImportPath string
	Name       string // the package clause name (may differ from path basename)
	Dir        string
	GoFiles    []string // sorted paths (absolute when Dir is), filtered by build constraints, cgo files skipped
	Standard   bool     // inside GOROOT
	ModulePath string   // module path when known, "" otherwise
	// Lang is the `go` directive of the module enclosing Dir (raw text like
	// "1.26.0"); "" when the directory is outside any module. Each file's
	// effective -lang still honors its own //go:build version constraint.
	Lang string
}

// ErrNoBuildableGoFiles marks directories whose constraint-filtered file
// list is empty. Callers need errors.Is because the message carries file
// and constraint detail.
var ErrNoBuildableGoFiles = errors.New("no buildable Go source files")

// ErrUnresolved matches, under errors.Is, an error from
// [GoScanResolver.Locate] when no directory is found for the import path;
// the error message is not changed. A package that is found but cannot be
// read (no buildable Go files, a broken replace directive) does not
// match, so callers can tell "nothing there" from "there but broken".
// A missing directory passed to [GoScanResolver.LocateDir] matches
// fs.ErrNotExist instead.
var ErrUnresolved = errors.New("resolve: no such package")

// unresolved marks a locate miss for errors.Is without changing the
// reported message.
type unresolved struct{ err error }

func (e unresolved) Error() string { return e.err.Error() }
func (e unresolved) Unwrap() error { return e.err }
func (e unresolved) Is(target error) bool {
	return target == ErrUnresolved
}

// markUnresolved wraps a locate failure as ErrUnresolved; the message
// is unchanged. Only a miss is marked — a resolved-but-broken module
// graph (locator.ErrBrokenConfig) or a found-but-rejected nested module
// (locator.ErrNestedModule) passes through unmarked so the Lookup* soft
// loaders keep it loud instead of answering nil.
func markUnresolved(err error) error {
	if errors.Is(err, locator.ErrBrokenConfig) || errors.Is(err, locator.ErrNestedModule) {
		return err
	}
	return unresolved{err}
}

// Resolver locates a package. Implementations must not resolve the
// package's own imports; the caller locates each import when it needs it.
type Resolver interface {
	// Locate resolves an import path (e.g. "fmt", "github.com/x/y").
	// fromDir is the importing package's directory, or "" when there is
	// none.
	Locate(ctx context.Context, fromDir, importPath string) (*PackageMeta, error)
	// LocateDir resolves a filesystem directory (e.g. "./app") — used for
	// the entry package, which need not have an import path.
	LocateDir(ctx context.Context, dir string) (*PackageMeta, error)
}

// FileListResolver can turn a go-run-style list of named .go files
// into a single package meta, like `go run a.go b.go`. Resolvers that
// cannot answer simply do not implement it.
type FileListResolver interface {
	// LocateFiles resolves a list of .go file paths into one package
	// meta (all files in one directory, same package clause).
	LocateFiles(ctx context.Context, files []string) (*PackageMeta, error)
}

// ReadPackageFiles lists the files of the package in dir as
// importPath, without a [Resolver]. Files are filtered with go/build's
// match rules for cfg (//go:build constraints, _GOOS/_GOARCH suffixes,
// _test.go); use [FileScopeFiles] instead to keep files excluded by build
// constraints. Files importing "C" are skipped, as cgo is not supported.
// Name is the package clause most of the files declare. It reports an
// error when go/build cannot read a candidate file, or when no buildable
// file remains. ModulePath is left empty. cfg.AllowedRoots is not checked.
func ReadPackageFiles(dir, importPath string, cfg BuildConfig) (*PackageMeta, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("reading package dir %s: %w", dir, err)
	}
	ctx := cfg.DirContext(dir)

	var files []string
	var rejected []string // files MatchFile could not even read/parse
	excluded := 0         // files build constraints filtered out
	cgo := 0              // matched files skipped for importing "C"
	clauses := map[string]int{}
	clauseOrder := []string{} // first-seen; os.ReadDir is sorted by name
	fset := token.NewFileSet()
	for _, e := range entries {
		fname := e.Name()
		if e.IsDir() || !strings.HasSuffix(fname, ".go") || strings.HasSuffix(fname, "_test.go") ||
			strings.HasPrefix(fname, "_") || strings.HasPrefix(fname, ".") {
			// _- and .-prefixed files are invisible to the Go build
			// system entirely — MatchFile would reject them by NAME,
			// not by constraint, so they must not inflate excluded.
			continue
		}
		match, err := ctx.MatchFile(dir, fname)
		if err != nil {
			rejected = append(rejected, err.Error())
			continue
		}
		if !match {
			excluded++
			continue
		}
		abs := filepath.Join(dir, fname)
		if f, err := parser.ParseFile(fset, abs, nil, parser.ImportsOnly); err == nil && f != nil {
			// go/build only lists cgo files under CgoEnabled, and the
			// interpreter cannot link native code, so a directory walk
			// skips them like ignored files (an explicitly named file
			// still fails at index time).
			if ImportsC(f) {
				cgo++
				continue
			}
			if clauses[f.Name.Name] == 0 {
				clauseOrder = append(clauseOrder, f.Name.Name)
			}
			clauses[f.Name.Name]++
		}
		files = append(files, abs)
	}
	if len(rejected) > 0 {
		// A file MatchFile cannot even read or parse would vanish from
		// the index with no other error channel — the package then
		// reads as complete while missing decls and import edges.
		// `go build` fails on the same files, so fail here and name
		// them rather than building a partial package.
		return nil, fmt.Errorf("reading package dir %s: %s", dir, strings.Join(rejected, "; "))
	}
	if len(files) == 0 {
		// "no buildable Go source files" alone cannot tell a permission
		// problem from a //go:build exclusion — name the package and why.
		what := dir
		if importPath != "" && !strings.HasPrefix(importPath, "<") {
			what = fmt.Sprintf("package %s (%s)", importPath, dir)
		}
		var reasons []string
		if excluded > 0 {
			reasons = append(reasons, fmt.Sprintf("%d excluded by build constraints", excluded))
		}
		if cgo > 0 {
			reasons = append(reasons, fmt.Sprintf("%d skipped (cgo is not supported)", cgo))
		}
		if len(reasons) > 0 {
			return nil, fmt.Errorf("%w in %s: %s", ErrNoBuildableGoFiles, what, strings.Join(reasons, ", "))
		}
		return nil, fmt.Errorf("%w in %s", ErrNoBuildableGoFiles, what)
	}
	// The package clause is a majority vote over every matched file —
	// a mixed directory (already a `go build` failure) must not take
	// its canonical name from whichever file sorts first, which can be
	// the minority clause. Ties keep the alphabetically-first clause.
	name := ""
	best := 0
	for _, c := range clauseOrder {
		if clauses[c] > best {
			best, name = clauses[c], c
		}
	}
	sort.Strings(files)
	return &PackageMeta{
		ImportPath: importPath,
		Name:       name,
		Dir:        dir,
		GoFiles:    files,
		Standard:   strings.HasPrefix(dir, build.Default.GOROOT),
		Lang:       ModuleLang(dir),
	}, nil
}

// ImportsC reports whether the parsed file imports "C", the cgo
// pseudo-package (any import spelling — import "C", import C "C",
// import _ "C").
func ImportsC(f *ast.File) bool {
	for _, is := range f.Imports {
		if path, err := strconv.Unquote(is.Path.Value); err == nil && path == "C" {
			return true
		}
	}
	return false
}

// LooksLikeDir reports whether path names a filesystem location rather
// than an import path: it starts with "." or is absolute.
func LooksLikeDir(path string) bool {
	return strings.HasPrefix(path, ".") || filepath.IsAbs(path)
}
