package testrun

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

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
	scanned, err := resolve.ScanRepo(root)
	if err != nil {
		return err
	}
	// ScanRepo's paths have root's symlinks resolved
	abs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	if abs, err = filepath.EvalSymlinks(abs); err != nil {
		return err
	}
	moduleDir := enclosingModuleDir(abs)

	rep := newReport(out, o.Verbose)
	matched, failed := false, false
	for _, p := range scanned {
		if p.ModuleDir != moduleDir {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		testable, err := hasTests(p.Dir, o)
		if errors.Is(err, resolve.ErrNoBuildableGoFiles) {
			continue // build constraints exclude every file: no package here
		}
		matched = true
		if err == nil && !testable {
			fmt.Fprintf(out, "?   \t%s\t[no test files]\n", p.ImportPath)
			continue
		}
		if err == nil {
			po := o
			po.Dir = p.Dir
			err = runPackage(ctx, po, true)
		}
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
			rep.buildFailed(p.ImportPath, 0, "setup failed")
		}
		if o.FailFast {
			break
		}
	}
	if !matched {
		return fmt.Errorf("%s matched no packages", o.Dir)
	}
	if failed {
		fmt.Fprintln(out, "FAIL")
		return ErrFailed
	}
	return nil
}

// hasTests reports whether the build configuration selects a test file in
// dir. Without one, the error is what loading the non-test files gives.
func hasTests(dir string, o Options) (bool, error) {
	scan, _, cfg, err := scanForRun(dir, o.Tags, o.Tagged)
	if err != nil {
		return false, err
	}
	if len(scan.all)+len(scan.rejected)+len(scan.cgoSkipped) > 0 {
		return true, nil
	}
	_, err = resolve.ReadPackageFiles(dir, "", cfg)
	return false, err
}

// enclosingModuleDir returns the directory of the go.mod governing dir, or
// "" without one — the spelling of [resolve.RepoPackage.ModuleDir].
func enclosingModuleDir(dir string) string {
	for d := dir; ; d = filepath.Dir(d) {
		if st, err := os.Stat(filepath.Join(d, "go.mod")); err == nil && !st.IsDir() {
			return d
		}
		if filepath.Dir(d) == d {
			return ""
		}
	}
}
