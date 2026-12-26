package testrun

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/resolve"
)

// setupError is a failing Options.Setup. It is the embedder's error, not
// one package's, so it ends a dir/... run.
type setupError struct{ err error }

func (e *setupError) Error() string { return "minigo test: setup failed: " + e.err.Error() }
func (e *setupError) Unwrap() error { return e.err }

// patternRoot reports whether dir is a "root/..." pattern, and its root.
func patternRoot(dir string) (string, bool) {
	if dir == "..." {
		return ".", true
	}
	root, ok := strings.CutSuffix(filepath.ToSlash(dir), "/...")
	if !ok {
		return "", false
	}
	if root == "" {
		root = "/"
	}
	return filepath.FromSlash(root), true
}

// runTree tests the packages below root one after another, each on its own
// engine and from its own directory. Like the go tool it stays inside
// root's module.
func runTree(ctx context.Context, o Options, root string) error {
	out := o.Out
	if out == nil {
		out = io.Discard
	}
	// a bad -run is the caller's mistake, not a failure of every package
	if _, err := compileRun(o.Run); err != nil {
		return err
	}
	dirs, unreadable, err := packageDirs(root)
	if err != nil {
		return err
	}
	r, err := resolve.NewGoScanResolver(root, resolve.BuildConfig{Tags: o.Tags})
	if err != nil {
		return err
	}

	rep := newReport(out, o.Verbose)
	total := len(dirs)
	if o.ChangedSince != "" && total > 0 {
		if dirs, err = onlyAffected(ctx, o, rep, root, dirs); err != nil {
			return err
		}
	}
	for _, err := range unreadable {
		rep.note("%v", err)
	}
	// The packages of a module load mostly the same files.
	o.assets = minigo.NewAssetCache()
	matched, failed := false, len(unreadable) > 0
	for _, dir := range dirs {
		if failed && o.FailFast {
			break
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		po := o
		po.Dir = dir
		err := runPackage(ctx, po, true)
		if errors.Is(err, errNoPackage) {
			continue
		}
		matched = true
		if err == nil {
			continue
		}
		var se *setupError
		if errors.As(err, &se) {
			return err
		}
		failed = true
		if !errors.Is(err, ErrFailed) {
			rep.note("%v", err)
			rep.buildFailed(dirImportPath(r, dir), 0, "setup failed")
		}
	}
	if !matched && !failed && len(dirs) == total {
		return fmt.Errorf("%s matched no packages", o.Dir)
	}
	if failed {
		fmt.Fprintln(out, "FAIL")
		return ErrFailed
	}
	return nil
}

// onlyAffected returns those of dirs, all in one repository, that
// o.ChangedSince selects, and reports how many there are: a run that tests
// nothing must not look like one that tested everything.
func onlyAffected(ctx context.Context, o Options, rep *report, dir string, dirs []string) ([]string, error) {
	s, err := selectChanged(ctx, dir, o.ChangedSince)
	if err != nil {
		return nil, err
	}
	for _, w := range s.Warnings {
		rep.note("%s", w)
	}
	var out []string
	for _, d := range dirs {
		if !s.Skip(d) {
			out = append(out, d)
		}
	}
	rep.note("%d of %d packages affected since %s", len(out), len(dirs), o.ChangedSince)
	return out, nil
}

// errNoPackage is runPackage's answer in a dir/... run for a directory whose
// every file the build constraints exclude.
var errNoPackage = errors.New("no package in directory")

// packageDirs returns the directories below root that hold Go files of
// root's module, in the go tool's order. It does not enter a nested module,
// nor read its go.mod. A directory below root that cannot be read is
// reported in unreadable and the walk goes on, as go test does.
func packageDirs(root string) (dirs []string, unreadable []error, err error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, nil, err
	}
	// WalkDir does not follow a symlinked root
	if abs, err = filepath.EvalSymlinks(abs); err != nil {
		return nil, nil, err
	}
	err = filepath.WalkDir(abs, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == abs {
				return err
			}
			unreadable = append(unreadable, err)
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if path != abs {
			name := d.Name()
			if name == "vendor" || name == "testdata" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
				return fs.SkipDir
			}
			if st, err := os.Stat(filepath.Join(path, "go.mod")); err == nil && !st.IsDir() {
				return fs.SkipDir
			}
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			return nil // WalkDir reports it next
		}
		if slices.ContainsFunc(entries, isGoFile) {
			dirs = append(dirs, path)
		}
		return nil
	})
	return dirs, unreadable, err
}

// isGoFile reports whether the go tool reads e as a source file.
func isGoFile(e fs.DirEntry) bool {
	name := e.Name()
	return !e.IsDir() && strings.HasSuffix(name, ".go") && !strings.HasPrefix(name, ".") && !strings.HasPrefix(name, "_")
}
