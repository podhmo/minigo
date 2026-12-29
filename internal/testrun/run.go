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
	if o.ScriptProfiler != nil {
		opts = append(opts, minigo.WithScriptProfiler(o.ScriptProfiler))
	}
	return opts
}

// isolatedSession forks the suite engine and reloads the test packages,
// named by refs in load order, in the fork. Parse caches remain shared, while package globals, init state,
// and mutations made by earlier tests stay behind in the parent session.
func isolatedSession(ctx context.Context, e *minigo.Engine, suite *mtesting.Suite, refs []string) (*minigo.Engine, []*runtime.Package, *runtime.Package, error) {
	se := e.NewSession()
	se.Bind("testing", mtesting.Symbols(suite))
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
	if slices.Contains(o.Empty, "testing") {
		return errors.New("--empty testing: the test runner provides this package")
	}
	if o.Out != nil {
		locked, release := lockOutput(o.Out)
		defer release()
		o.Out = locked
	}
	if root, ok := patternRoot(o.Dir); ok {
		return runTree(ctx, o, root)
	}
	if o.ChangedSince != "" {
		dir, err := filepath.Abs(o.Dir)
		if err != nil {
			return err
		}
		if dir, err = filepath.EvalSymlinks(dir); err != nil {
			return err
		}
		out := o.Out
		if out == nil {
			out = io.Discard
		}
		dirs, err := onlyAffected(ctx, o, newReport(out, o.Verbose), dir, []string{dir})
		if err != nil || len(dirs) == 0 {
			return err
		}
	}
	return runPackage(ctx, o, false)
}

// scriptFmtUsable reports whether t.Log can format with the script's fmt. A
// denied package must not fail a test that only logs, as it would when fmt or
// something that fmt's source imports is denied.
func scriptFmtUsable(modes map[string]minigo.PackageMode) bool {
	if modes["fmt"] != minigo.ModeSource {
		return modes["fmt"] != minigo.ModeDeny
	}
	for _, m := range modes {
		if m == minigo.ModeDeny {
			return false
		}
	}
	return true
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

	var located resolve.Resolver = vr
	var cached *passEntry
	stopCapture := func() {}
	if _, perTask := out.(runtime.TaskOutputWriter); o.CacheDir != "" && o.Setup == nil && !failed && !noTestFiles && !perTask {
		cached = openPass(ctx, o, scan, meta, vr)
	}
	if cached != nil {
		if p, ok := cached.lookup(ctx); ok {
			if _, err := io.WriteString(out, p.Output); err != nil {
				return err
			}
			rep.cached, rep.noTestsRan = true, p.NoTestsRan
			rep.finish(importPath, false, 0)
			return nil
		}
		var stop, release func()
		located, stop = cached.record()
		defer stop()
		direct := out
		out, release = lockOutput(io.MultiWriter(out, &cached.output))
		rep.w = out
		stopCapture = func() { release(); rep.w = direct }
		defer stopCapture()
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
	if o.assets != nil {
		opts = append(opts, minigo.WithAssetCache(o.assets))
	}
	e := minigo.NewEngine(abs, opts...)
	e.WithResolver(located)
	e.Bind("testing", mtesting.Symbols(suite))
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
		if err := discoverTests(disc, pkg, i, testSet, abs); err != nil {
			rep.note("%v", err)
			rep.buildFailed(importPath, time.Since(start), "setup failed")
			return ErrFailed
		}
	}

	for _, m := range disc.Malformed {
		rep.note("%s: %s has a signature minigo test does not run (%s)", m.Pos, m.Name, m.Why)
	}
	for _, u := range disc.Unsupported {
		rep.note("%s: %s: %s is not supported", u.Pos, u.What, u.Name)
		failed = true
	}

	testingPkg, err := e.Package(ctx, "testing")
	if err != nil {
		return err
	}

	if scriptFmtUsable(modes) {
		// a run that empties fmt has neither
		suite.Sprintf, _ = e.Member(ctx, "fmt", "Sprintf")
		suite.Sprintln, _ = e.Member(ctx, "fmt", "Sprintln")
	}

	// newProcess prepares a process of eng, with TestMain in charge if there
	// is one.
	newProcess := func(ctx context.Context, eng *minigo.Engine, testing *runtime.Package, pkgs []*runtime.Package) (*testProcess, error) {
		p := &testProcess{engine: eng, testingPkg: testing}
		suite.Getwd, _ = eng.Member(ctx, "os", "Getwd")
		suite.Chdir, _ = eng.Member(ctx, "os", "Chdir")
		if m := disc.Main; m != nil {
			fn, err := eng.Member(ctx, refs[m.Pkg], m.Name)
			if err != nil {
				return nil, err
			}
			p.main = &mtesting.Main{Pkgs: pkgs, Fn: fn}
		}
		return p, nil
	}
	proc, err := newProcess(ctx, e, testingPkg, pkgs)
	if err != nil {
		return err
	}
	defer func() { _ = proc.stop() }() // for the early returns
	failfast := false
	ran := 0
	skippedByMain := false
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
			announce := func() {
				if suite.Verbose {
					rep.emitLine("=== RUN   " + ti.Name)
				}
			}
			testCtx := ctx
			var cancelTest context.CancelFunc
			if o.TestTimeout > 0 {
				testCtx, cancelTest = context.WithTimeout(ctx, o.TestTimeout)
				defer cancelTest()
			}
			runPkgs := pkgs
			if o.Isolate {
				se, sePkgs, seTestingPkg, err := isolatedSession(testCtx, e, suite, refs)
				if err != nil {
					announce()
					t.SetVerdict(mtesting.Trap, err.Error())
					rep.testDone(t)
					failed = true
					continue
				}
				runPkgs = sePkgs
				if proc, err = newProcess(testCtx, se, seTestingPkg, sePkgs); err != nil {
					return err
				}
			}
			if err := proc.await(testCtx); err != nil {
				// TestMain chose not to run the tests, or could not
				if ctx.Err() == nil && err.err != nil {
					rep.note("%v", err)
					failed = true
				}
				skippedByMain = true
				break loop
			}
			announce()
			tt := &mtesting.TopTest{T: t, Pkgs: runPkgs}
			var cerr error
			if tt.Fn, cerr = proc.engine.Member(testCtx, refs[ti.Pkg], ti.Name); cerr == nil {
				cerr = proc.run(testCtx, tt)
				// A test left behind when its time was up still owns tt, so
				// Started is read last.
				if cerr != nil && testCtx.Err() == nil && !tt.Started {
					// The process ended before this test, which gets a new one.
					rep.note(endedBetweenTests, cerr)
					failed = true
					if o.FailFast {
						failfast = true
						suite.Halt()
					}
					cerr = proc.run(testCtx, tt)
				}
			}
			if cerr == nil {
				cerr = tt.InitErr
			}
			if o.Isolate || o.TestTimeout > 0 {
				// The session, or testCtx, ends with this test.
				if err := proc.stop(); cerr == nil {
					cerr = err
				}
			}
			if slices.ContainsFunc(runPkgs, initFailed) && !(o.Isolate && errors.Is(cerr, context.DeadlineExceeded)) {
				// init failed: the remaining tests would all die the
				// same way — report once and stop scheduling.
				rep.note("%s: package initialization failed: %v", ti.Pos, cerr)
				t.SetVerdict(mtesting.Trap, cerr.Error())
				rep.testDone(t)
				failed = true
				break loop
			}
			if cerr != nil {
				verdict := mtesting.Trap
				if _, ok := cerr.(*runtime.Panic); ok { // on another goroutine
					verdict = mtesting.Panic
				}
				t.SetVerdict(verdict, cerr.Error())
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
	if ran == 0 && ctx.Err() == nil {
		proc.start(ctx) // go test runs TestMain even with no test to run
	}
	if err := proc.stop(); err != nil && ctx.Err() == nil {
		var ended *mainEnded
		if !errors.As(err, &ended) {
			rep.note(endedBetweenTests, err)
			failed = true
		} else if ended.err != nil {
			rep.note("%v", ended)
			failed = true
		}
	}
	if ctx.Err() == context.DeadlineExceeded {
		rep.timedOut(o.Timeout)
		failed = true
	}
	if ran == 0 && !failed && !skippedByMain {
		rep.noTests()
	}
	if cached != nil && !failed && ctx.Err() == nil {
		stopCapture() // a goroutine may still be printing
		cached.save(rep.noTestsRan)
	}
	rep.finish(importPath, failed, time.Since(start))
	if failed {
		return ErrFailed
	}
	return nil
}

func initFailed(p *runtime.Package) bool { return p.State() == runtime.Failed }

// endedBetweenTests reports a process that a goroutine of a finished test ended.
const endedBetweenTests = "a goroutine that a finished test left running ended the process: %v"

// testProcess runs tests one after another in a single script process, as
// the test binary of go test does: a goroutine or an open connection that
// one test leaves behind is still there for the next. A test that ends the
// process, by a timeout or a panic on another goroutine, makes the next one
// start a new process.
type testProcess struct {
	engine     *minigo.Engine
	testingPkg *runtime.Package
	main       *mtesting.Main // nil without a TestMain

	queue *mtesting.Queue // nil when no process is running
	exit  chan error      // receives how the process ended
}

// mainEnded is how a process ends when TestMain ended it, not a test.
type mainEnded struct {
	err error // nil for a return or os.Exit(0)
}

func (e *mainEnded) Error() string {
	if e.err == nil {
		return "TestMain ended"
	}
	return "TestMain: " + e.err.Error()
}

// start starts the process unless it is running.
func (p *testProcess) start(ctx context.Context) {
	if p.queue != nil {
		return
	}
	p.queue = mtesting.NewQueue()
	p.queue.Main = p.main
	p.exit = make(chan error, 1)
	go func(q *mtesting.Queue, exit chan<- error) {
		_, err := p.engine.Call(ctx, p.testingPkg, "__run", &runtime.GoValue{V: q})
		exit <- err
	}(p.queue, p.exit)
}

// await returns once the process takes tests, or tells how TestMain ended
// without a call of m.Run.
func (p *testProcess) await(ctx context.Context) *mainEnded {
	if p.main == nil {
		return nil
	}
	p.start(ctx)
	select {
	case <-p.queue.Ready:
		return nil
	case err := <-p.exit:
		p.queue = nil
		return &mainEnded{err}
	}
}

// run runs tt to its verdict. An error means the process ended instead,
// before tt began unless tt.Started.
func (p *testProcess) run(ctx context.Context, tt *mtesting.TopTest) error {
	p.start(ctx)
	// A test blocked in a host call, such as a read from a connection, does
	// not see that the time is up. It is left behind then.
	expired, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := context.AfterFunc(ctx, func() {
		select {
		case <-time.After(unwindTime):
		case <-expired.Done():
		}
		cancel()
	})
	defer stop()
	var err error
	select {
	case p.queue.Tests <- tt:
		select {
		case <-p.queue.Done:
			return nil
		case err = <-p.exit:
		case <-expired.Done():
		}
	case err = <-p.exit:
	case <-expired.Done():
	}
	// Unless the time expired, the interpreter has finished unwinding, so
	// nothing of this process overlaps the next test.
	p.queue = nil
	if ctx.Err() != nil {
		return fmt.Errorf("test timed out: %w", ctx.Err())
	}
	if err == nil {
		err = mtesting.ErrExitZero
	}
	return err
}

// unwindTime is how long a test has to end after the time for the run is up.
const unwindTime = 2 * time.Second

// stop ends the process and the goroutines the tests left running. An error
// means that one of those had ended the process already.
func (p *testProcess) stop() error {
	if p.queue == nil {
		return nil
	}
	q := p.queue
	p.queue = nil
	close(q.Tests)
	err := <-p.exit
	if err == nil && q.Ended {
		err = mtesting.ErrExitZero
	}
	if q.Main != nil && !q.Ended && err != nil {
		var exit *runtime.ExitRequest
		if q.Code != 0 && errors.As(err, &exit) && exit.Code == q.Code {
			return nil // os.Exit(m.Run()) after a test failed
		}
		return &mainEnded{err}
	}
	return err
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
