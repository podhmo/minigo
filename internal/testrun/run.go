package testrun

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/testrun/mtesting"
	"github.com/podhmo/minigo/resolve"
)

// ErrFailed is Run's result when the suite ran but did not pass:
// cmd/minigo maps it to exit 1 without printing again (the report
// already said FAIL).
var ErrFailed = errors.New("minigo test: not all tests passed")

// engineOptions translates the harness options into engine configuration.
// Traceback paths default to the host process cwd — the terminal minigo test
// was invoked from — rather than the tested package directory.
func engineOptions(o Options, out io.Writer, arg0 string, buildCfg resolve.BuildConfig, modes map[string]minigo.PackageMode) []minigo.Option {
	tracebackDir, wdErr := os.Getwd()
	mode := runtime.TracebackFolded
	if o.FullTrace || os.Getenv("MINIGO_TRACEBACK") == "all" {
		mode = runtime.TracebackFull
	}
	opts := []minigo.Option{
		minigo.WithOutput(out),
		minigo.WithArgs([]string{arg0}),
		minigo.WithBuildConfig(buildCfg),
		minigo.WithPackageModes(modes),
		minigo.WithTracebackMode(mode),
	}
	if wdErr == nil {
		opts = append(opts, minigo.WithTracebackDir(tracebackDir))
	}
	return opts
}

// isolatedSession forks the suite engine and reloads the test packages,
// named by refs in load order, in the fork. Parse caches remain shared, while package globals, init state,
// and mutations made by earlier tests stay behind in the parent session.
func isolatedSession(ctx context.Context, e *minigo.Engine, suite *mtesting.Suite, refs []string) (*minigo.Engine, []*runtime.Package, *runtime.Package, error) {
	se := e.NewSession()
	se.Bind("testing", mtesting.Symbols(suite))
	se.Bind("flag", mtesting.FlagSymbols(suite))
	pkgs, err := loadPackages(ctx, se, refs)
	if err != nil {
		return nil, nil, nil, err
	}
	testingPkg, err := se.Package(ctx, "testing")
	if err != nil {
		return nil, nil, nil, err
	}
	return se, pkgs, testingPkg, nil
}

// loadPackages loads refs in order. The order matters: once the test
// variant is cached under its import path, the external package's import
// of that path gets the variant, export_test.go helpers included.
func loadPackages(ctx context.Context, e *minigo.Engine, refs []string) ([]*runtime.Package, error) {
	pkgs := make([]*runtime.Package, len(refs))
	for i, ref := range refs {
		pkg, err := e.Package(ctx, ref)
		if err != nil {
			return nil, err
		}
		pkgs[i] = pkg
	}
	return pkgs, nil
}

// variantResolver splices the internal *_test.go files into the entry
// directory's LocateDir result — the test-variant build — and answers
// external.ImportPath with the external test package, while every other
// resolution passes through untouched.
type variantResolver struct {
	inner     *resolve.GoScanResolver
	dir       string // absolute
	testFiles []string
	pkgName   string // clause the internal test files declare

	hasExternal bool                 // the directory has external test files
	external    *resolve.PackageMeta // the <pkgName>_test package; nil without external test files
}

func (r *variantResolver) Locate(ctx context.Context, fromDir, importPath string) (*resolve.PackageMeta, error) {
	if r.external != nil && importPath == r.external.ImportPath {
		return r.external, nil
	}
	return r.inner.Locate(ctx, fromDir, importPath)
}

func (r *variantResolver) LocateDir(ctx context.Context, dir string) (*resolve.PackageMeta, error) {
	meta, err := r.inner.LocateDir(ctx, dir)
	if err != nil {
		// Only an empty constraint-filtered file list means test-only;
		// `go test` builds those test files alone.
		if dir == r.dir && errors.Is(err, resolve.ErrNoBuildableGoFiles) {
			if len(r.testFiles) > 0 || r.hasExternal {
				return r.testOnlyMeta(dir), nil
			}
		}
		return nil, err
	}
	if path, ok := strings.CutPrefix(meta.ImportPath, "std/"); ok && meta.Standard {
		// GOROOT/src is a module called std, but its packages are
		// imported without that prefix
		cp := *meta
		cp.ImportPath = path
		meta = &cp
	}
	if meta.Dir == r.dir && len(r.testFiles) > 0 {
		cp := *meta
		cp.GoFiles = append(append([]string{}, meta.GoFiles...), r.testFiles...)
		sort.Strings(cp.GoFiles)
		return &cp, nil
	}
	return meta, nil
}

// dirImportPath returns the import path of dir in the module of r.
func dirImportPath(r *resolve.GoScanResolver, dir string) string {
	if mp, root := r.ModulePath(), r.RootDir(); mp != "" && root != "" {
		if rel, err := filepath.Rel(root, dir); err == nil && !strings.HasPrefix(rel, "..") {
			return path.Join(mp, filepath.ToSlash(rel)) // rel is "." at the module root
		}
	}
	return "<dir>" + dir // LocateDir's spelling for a module-less directory
}

// testOnlyMeta synthesizes a PackageMeta for a directory that has
// *_test.go files but no buildable non-test sources.
func (r *variantResolver) testOnlyMeta(dir string) *resolve.PackageMeta {
	files := append([]string{}, r.testFiles...)
	sort.Strings(files)
	return &resolve.PackageMeta{
		ImportPath: dirImportPath(r.inner, dir),
		Name:       r.pkgName,
		Dir:        dir,
		GoFiles:    files,
		ModulePath: r.inner.ModulePath(),
		Lang:       resolve.ModuleLang(dir),
	}
}

// Run executes `minigo test <dir>`, or `minigo test <dir>/...` for every
// package below dir. It returns nil on all-pass, [ErrFailed] on any
// failure outcome, and another error for operational failures (the
// directory cannot be scanned, ...).
func Run(ctx context.Context, o Options) error {
	for _, p := range o.Empty {
		if p == "testing" || p == "flag" {
			return fmt.Errorf("--empty %s: the test runner provides this package", p)
		}
	}
	if root, ok := patternRoot(o.Dir); ok {
		return runTree(ctx, o, root)
	}
	return runPackage(ctx, o, false)
}

// runPackage tests one package directory: build the package's test variant and
// external test package, discover TestXxx functions, run them one Engine.Call each, and write
// the `go test -v` shaped report to o.Out. inTree selects the terser
// quiet report of a multi-package run.
func runPackage(ctx context.Context, o Options, inTree bool) error {
	out := o.Out
	if out == nil {
		out = io.Discard
	}
	rep := newReport(out, o.Verbose)
	rep.inTree = inTree
	start := time.Now()

	abs, err := filepath.Abs(o.Dir)
	if err != nil {
		return err
	}
	if st, err := os.Stat(abs); err != nil {
		return fmt.Errorf("%w", err)
	} else if !st.IsDir() {
		return fmt.Errorf("%s is not a directory", o.Dir)
	}

	match, err := compileRun(o.Run)
	if err != nil {
		return err
	}

	scan, gated, buildCfg, err := scanForRun(abs, o.Tags, o.Tagged)
	if err != nil {
		return err
	}

	// The suite state the facade reads (-short, -v, ctx, deadline).
	suite := &mtesting.Suite{
		Short:    o.Short,
		Verbose:  o.Verbose,
		FailFast: o.FailFast,
		Emit:     rep.emitLine,
		Ctx:      ctx,
		Match:    match,
	}
	if o.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, o.Timeout)
		defer cancel()
		suite.Ctx = ctx
		suite.Deadline = time.Now().Add(o.Timeout)
	}

	// problems block the build the way go build would reject the dir:
	// unreadable test files, and test files with a third package clause.
	failed := false
	for _, p := range scan.rejected {
		rep.note("%s", p)
		failed = true
	}
	for _, f := range scan.other {
		rep.note("%s: package clause is neither the package's name nor <name>_test", relPath(abs, f))
		failed = true
	}
	for _, f := range scan.cgoSkipped {
		rep.note("%s: imports \"C\" — cgo is not supported, file skipped", relPath(abs, f))
		failed = true
	}

	// The test variant: the directory's own build files plus the
	// internal *_test.go files, via a resolver that splices them into
	// LocateDir's file list for this directory only.
	var resolverOpts []resolve.GoScanOption
	if o.GOROOT != "" {
		resolverOpts = append(resolverOpts, resolve.WithGOROOT(o.GOROOT))
	}
	inner, err := resolve.NewGoScanResolver(abs, buildCfg, resolverOpts...)
	if err != nil {
		return err
	}
	vr := &variantResolver{inner: inner, dir: abs, testFiles: scan.internal, pkgName: scan.pkgName, hasExternal: len(scan.external) > 0}

	// Locate before building: the meta carries the import path for the
	// trailer, and a locate failure is "[setup failed]" where a build
	// failure is "[build failed]" (go test's wording).
	importPath := pathOfDir(abs)
	if inTree {
		importPath = dirImportPath(inner, abs)
	}
	noTestFiles := inTree && len(scan.all)+len(scan.rejected)+len(scan.cgoSkipped) == 0
	meta, err := vr.LocateDir(ctx, abs)
	if err != nil {
		if noTestFiles && errors.Is(err, resolve.ErrNoBuildableGoFiles) {
			return errNoPackage
		}
		rep.note("%v", err)
		rep.buildFailed(importPath, time.Since(start), "setup failed")
		return ErrFailed
	}
	importPath = meta.ImportPath

	// go test's order: the variant's tests, then the external package's.
	// A directory of external test files only has no variant to load.
	var refs []string
	if len(meta.GoFiles) > 0 {
		refs = append(refs, abs)
	}
	if len(scan.external) > 0 {
		vr.external = &resolve.PackageMeta{
			// go list's spelling, which neither an import nor a host
			// binding can name
			ImportPath: importPath + "_test [" + importPath + ".test]",
			Name:       scan.pkgName + "_test",
			Dir:        abs,
			GoFiles:    scan.external,
			ModulePath: meta.ModulePath,
			Lang:       meta.Lang,
		}
		refs = append(refs, vr.external.ImportPath)
	}

	// The test target itself must always be interpreted from source. A
	// host-bound package may expose the same import path for ordinary
	// scripts, but its bound package has no syntax index to scan for
	// TestXxx declarations.
	modes := map[string]minigo.PackageMode{importPath: minigo.ModeSource}
	for p, mode := range o.Modes {
		if p != importPath {
			modes[p] = mode
		}
	}
	opts := engineOptions(o, out, abs, buildCfg, modes)
	e := minigo.NewEngine(abs, opts...)
	e.WithResolver(vr)
	e.Bind("testing", mtesting.Symbols(suite))
	e.Bind("flag", mtesting.FlagSymbols(suite))
	for _, p := range o.Empty {
		e.Bind(p, nil)
	}
	if o.Setup != nil {
		if err := o.Setup(e); err != nil {
			return &setupError{err}
		}
	}

	pkgs, err := loadPackages(ctx, e, refs)
	if err != nil {
		rep.note("%v", err)
		rep.buildFailed(importPath, time.Since(start), "build failed")
		return ErrFailed
	}
	if noTestFiles {
		fmt.Fprintf(out, "?   \t%s\t[no test files]\n", importPath)
		return nil
	}

	testSet := map[string]bool{}
	for _, f := range append(slices.Clone(scan.internal), scan.external...) {
		// decl File.Name is slash-normalized (syntax.ParseFile)
		testSet[filepath.ToSlash(f)] = true
	}
	disc := &discovery{}
	for i, pkg := range pkgs {
		discoverTests(disc, pkg, i, testSet, abs)
	}

	for _, m := range disc.Malformed {
		rep.note("%s: %s has a signature minigo test does not run (%s)", m.Pos, m.Name, m.Why)
	}
	fatal := false
	for _, u := range disc.Unsupported {
		rep.note("%s: %s: %s is not supported", u.Pos, u.What, u.Name)
		failed = true
		if u.Fatal {
			fatal = true
		}
	}
	if fatal {
		rep.finish(importPath, true, time.Since(start))
		return ErrFailed
	}

	testingPkg, err := e.Package(ctx, "testing")
	if err != nil {
		return err
	}

	failfast := false
	ran := 0
	count := o.Count
	if count <= 0 {
		count = 1
	}
loop:
	for iter := 0; iter < count; iter++ {
		for _, ti := range disc.Tests {
			if !suite.MatchFullName(ti.Name) {
				continue
			}
			if gated != nil && !gated[ti.File] {
				rep.excludedByTag(ti.Name, o.Tagged)
				continue
			}
			if failfast || suite.Stop() || ctx.Err() != nil {
				break loop
			}
			ran++
			t := mtesting.NewT(suite, ti.Name, ti.Pos)
			if suite.Verbose {
				rep.emitLine("=== RUN   " + ti.Name)
			}
			testCtx := ctx
			var cancelTest context.CancelFunc
			if o.TestTimeout > 0 {
				testCtx, cancelTest = context.WithTimeout(ctx, o.TestTimeout)
				defer cancelTest()
			}
			runEngine, runPkgs, runTestingPkg := e, pkgs, testingPkg
			if o.Isolate {
				var err error
				runEngine, runPkgs, runTestingPkg, err = isolatedSession(testCtx, e, suite, refs)
				if err != nil {
					t.SetVerdict(mtesting.Trap, err.Error())
					rep.testDone(t)
					failed = true
					continue
				}
			}
			runPkg := runPkgs[ti.Pkg]
			cerr := callTest(testCtx, runEngine, runPkg, ti.Name, t)
			t.CancelContext()
			if runPkg.State() == runtime.Failed && !(o.Isolate && errors.Is(cerr, context.DeadlineExceeded)) {
				// init failed: the remaining tests would all die the
				// same way — report once and stop scheduling.
				rep.note("%s: package initialization failed: %v", ti.Pos, cerr)
				t.SetVerdict(mtesting.Trap, cerr.Error())
				rep.testDone(t)
				failed = true
				break loop
			}
			classifyCall(t, cerr)
			// t.Cleanup script funcs need a live process: run them in a
			// second Engine.Call against the bound __cleanup member.
			cleanupErr := runTopCleanups(testCtx, runEngine, runTestingPkg, t)
			// A cleanup failure after a dead test keeps the body's
			// PANIC/TRAP — folding its stopError into the flags would
			// downgrade the verdict. Otherwise re-evaluate the flags even
			// when cleanup returned nil: t.Error/t.Fatal inside cleanup
			// must change a PASS body into FAIL.
			if t.Verdict() != mtesting.Panic && t.Verdict() != mtesting.Trap {
				classifyCall(t, cleanupErr)
			}
			t.Finish()
			rep.testDone(t)
			if mtesting.FailedVerdict(t.Verdict()) {
				failed = true
				if o.FailFast {
					failfast = true
					suite.Halt()
				}
			}
		}
	}
	if ctx.Err() == context.DeadlineExceeded {
		rep.timedOut(o.Timeout)
		failed = true
	}
	if ran == 0 && !failed {
		rep.noTests()
	}
	rep.finish(importPath, failed, time.Since(start))
	if failed {
		return ErrFailed
	}
	return nil
}

// callAsync runs fn in a goroutine so the deadline can stop waiting.
// After expiry it still waits for the killed interpreter to finish
// unwinding, so deferred work cannot overlap the next test.
func callAsync(ctx context.Context, fn func() error) error {
	ch := make(chan error, 1)
	go func() { ch <- fn() }()
	select {
	case err := <-ch:
		return err
	case <-ctx.Done():
		<-ch
		return fmt.Errorf("test timed out: %w", ctx.Err())
	}
}

// callTest invokes the test function through callAsync.
func callTest(ctx context.Context, e *minigo.Engine, pkg *runtime.Package, name string, t *mtesting.T) error {
	return callAsync(ctx, func() error {
		start := time.Now()
		_, err := e.Call(ctx, pkg, name, &runtime.GoValue{V: t})
		t.SetElapsed(time.Since(start))
		return err
	})
}

// callCleanup runs one top-level cleanup through the bound __cleanup
// member of the testing package in a fresh Engine.Call.
func callCleanup(ctx context.Context, e *minigo.Engine, testingPkg *runtime.Package, t *mtesting.T) error {
	return callAsync(ctx, func() error {
		_, err := e.Call(ctx, testingPkg, "__cleanup", &runtime.GoValue{V: t})
		return err
	})
}

// runTopCleanups drains top-level cleanups one Engine.Call each. A
// cleanup's own stop error is flag state rather than an execution error;
// keeping it would hide a panic raised by a later cleanup. Once the
// suite context is done, no further call starts: the timed-out cleanup
// was abandoned rather than stopped, so a dependent cleanup must not run
// concurrently with it.
func runTopCleanups(ctx context.Context, e *minigo.Engine, testingPkg *runtime.Package, t *mtesting.T) error {
	var first error
	for t.CleanupCount() > 0 {
		if ctx.Err() != nil {
			break
		}
		err := callCleanup(ctx, e, testingPkg, t)
		if err == nil {
			continue
		}
		if st, ok := mtesting.StopOf(err); ok && st == t {
			continue
		}
		if first == nil {
			first = err
		}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			break
		}
	}
	return first
}

// classifyCall folds an Engine.Call error into the test's verdict.
func classifyCall(t *mtesting.T, err error) {
	if err == nil {
		setFlagVerdict(t)
		return
	}
	if st, ok := mtesting.StopOf(err); ok && st == t {
		setFlagVerdict(t)
		return
	}
	if _, ok := err.(*runtime.Panic); ok {
		t.SetVerdict(mtesting.Panic, err.Error())
		return
	}
	t.SetVerdict(mtesting.Trap, err.Error())
}

// setFlagVerdict derives the verdict from the T's own flags after a
// normally-returned (or own-sentinel) call.
func setFlagVerdict(t *mtesting.T) {
	switch {
	case t.Failed():
		t.SetVerdict(mtesting.Fail, "")
	case t.Skipped():
		t.SetVerdict(mtesting.Skip, "")
	default:
		t.SetVerdict(mtesting.Pass, "")
	}
}

// compileRun splits -run into per-level unanchored regexps.
func compileRun(run string) ([]*regexp.Regexp, error) {
	if run == "" {
		return nil, nil
	}
	var out []*regexp.Regexp
	for _, pat := range splitSlash(run) {
		re, err := regexp.Compile(pat)
		if err != nil {
			return nil, fmt.Errorf("invalid -run %q: %w", run, err)
		}
		out = append(out, re)
	}
	return out, nil
}

// splitSlash splits a -run pattern on unescaped "/" — go's level
// separator.
func splitSlash(s string) []string {
	var out []string
	var cur []rune
	esc := false
	for _, r := range s {
		if esc {
			cur = append(cur, r)
			esc = false
			continue
		}
		if r == '\\' {
			esc = true
			cur = append(cur, r)
			continue
		}
		if r == '/' {
			out = append(out, string(cur))
			cur = nil
			continue
		}
		cur = append(cur, r)
	}
	return append(out, string(cur))
}

// pathOfDir is the package spelling for the trailer line: the
// directory's slash-cleaned absolute path.
func pathOfDir(dir string) string {
	return filepath.ToSlash(dir)
}

// relPath spells a scanned file like declPos does — relative to the
// package dir when it nests inside it.
func relPath(dir, file string) string {
	if rel, err := filepath.Rel(dir, file); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(file)
}
