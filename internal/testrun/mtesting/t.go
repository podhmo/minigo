// Package mtesting is the host-side facade for `minigo test`: it
// implements the script-visible *testing.T surface plus the runner
// state the bound "testing" package reads (testing.Short, t.Deadline).
// The runner binds it as the import path "testing"; it is NOT part of
// the default stdlib table, so `minigo run` scripts cannot import it.
package mtesting

import (
	"context"
	"errors"
	"fmt"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	goruntime "runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

// Verdict is a finished test's classification: PASS and SKIP are
// script-controlled outcomes, FAIL marks t.Error/t.Fatal use, PANIC an
// unrecovered script panic, and TRAP a minigo limitation (an error the
// VM cannot express — never recoverable by the script).
type Verdict int

const (
	Pass Verdict = iota
	Skip
	Fail
	Trap
	Panic
)

func (v Verdict) String() string {
	switch v {
	case Pass:
		return "PASS"
	case Skip:
		return "SKIP"
	case Fail:
		return "FAIL"
	case Trap:
		return "TRAP"
	case Panic:
		return "PANIC"
	}
	return "?"
}

// FailedVerdict reports whether v counts as a failure: SKIP does not
// propagate to a parent test's failure, the rest do.
func FailedVerdict(v Verdict) bool { return v == Fail || v == Trap || v == Panic }

// Event is one buffered report item of a finished test: a decorated log
// line, or a completed subtest whose own block nests inside this one.
type Event struct {
	Log   string // "file:line: message" (may span lines)
	Child *T
}

// Suite is the runner state the facade shares: flag values bound
// functions answer, and the output sink chatty (-v) lines stream into.
// The runner fills it once per `minigo test` invocation.
type Suite struct {
	Short    bool
	Verbose  bool
	FailFast bool
	// halt is the shared -failfast latch. Subtests consult it before
	// each nested Run, so a failure in one sibling stops later sibling
	// subtests instead of only later top-level tests.
	halt atomic.Bool
	// Emit writes one already-formatted runner line (=== RUN, === ATTR,
	// eager log lines in -v mode). Nil discards — the non-verbose report
	// buffers everything and never calls it.
	Emit func(line string)
	// Ctx is the suite context (with the -timeout deadline when set);
	// t.Context returns it.
	Ctx context.Context
	// Deadline is the suite's -timeout deadline for t.Deadline; zero
	// when -timeout was not given.
	Deadline time.Time
	// Match is the -run pattern, one unanchored regexp per name level
	// ("" means every test runs). Level deeper than len(Match) matches
	// unconditionally, like go test.
	Match []*regexp.Regexp
	// Sprintf and Sprintln are the script's fmt functions, which know
	// script values: their types, String methods and fields. Nil formats
	// the host form of the values instead.
	Sprintf, Sprintln runtime.Value

	// Getwd and Chdir are the script's os functions, whose working
	// directory is that of the engine and not of the process.
	Getwd, Chdir runtime.Value
}

// Halt records a failure for -failfast; Stop reports whether further
// tests or subtests must not be scheduled.
func (s *Suite) Halt()      { s.halt.Store(true) }
func (s *Suite) Stop() bool { return s != nil && s.halt.Load() }

// MatchFullName reports whether a slash-separated full test name
// matches the -run filter. Each pattern level applies to the same
// slash level of the full name; deeper levels than the pattern match
// unconditionally, like go test. Matching the full name keeps slashes
// inside a subtest name addressable (TestZones/America/New_York).
func (s *Suite) MatchFullName(name string) bool {
	parts := strings.Split(name, "/")
	for depth, re := range s.Match {
		if depth >= len(parts) {
			break
		}
		if !re.MatchString(parts[depth]) {
			return false
		}
	}
	return true
}

// T is the script-visible *testing.T. The runner creates one per test
// (t.Run creates children), hands it to the test function as a GoValue,
// and reads the verdict and buffered events back after the call.
//
// Method calls dispatch through [runtime.ScriptMethoder]: t.Run and
// t.Cleanup need raw script values (the callback func and a VMCaller
// to invoke it), so the reflected method set is only a method-set
// marker for `testing.TB`-typed helper parameters — every exported
// method is answered by ScriptMethod first.
type T struct {
	suite  *Suite
	parent *T
	name   string // full name chain: "TestX/sub/deep"
	pos    string // file:line of the test function's declaration
	depth  int

	// mu guards the mutable test state. Script goroutines may call T
	// methods concurrently even though top-level tests are scheduled
	// serially; callbacks are invoked only after releasing it.
	mu       sync.Mutex
	failed   bool
	skipped  bool
	finished bool
	parallel bool
	// denyParallel is set once the test changed state of the process
	denyParallel bool

	ctx    context.Context
	cancel context.CancelFunc

	events   []Event
	children []*T
	used     map[string]int             // child name dedup: "a#01" suffixes
	cleanups []any                      // func() (host) or runtime.Value (script fn)
	helpers  map[*runtime.Function]bool // script functions marked by t.Helper

	verdict    Verdict
	verdictErr string // detail line for PANIC/TRAP verdicts
	elapsed    time.Duration
}

// NewT creates the top-level test value for one TestXxx run: name is
// the leaf name (or a slash-chain when a -count round names it), pos
// its declaration's file:line.
func NewT(s *Suite, name, pos string) *T {
	parent := context.Background()
	if s != nil && s.Ctx != nil {
		parent = s.Ctx
	}
	ctx, cancel := context.WithCancel(parent)
	return &T{suite: s, name: name, pos: pos, used: map[string]int{}, ctx: ctx, cancel: cancel}
}

// newSub creates a child test with a context canceled before its own
// cleanups, like testing.T.Context.
func newSub(t *T, name string) *T {
	ctx, cancel := context.WithCancel(t.Context())
	return &T{suite: t.suite, parent: t, name: name, pos: t.pos, depth: t.depth + 1, used: map[string]int{}, ctx: ctx, cancel: cancel}
}

// cancelContext implements testing.T.Context's contract: the test's
// context is canceled before its cleanups run.
func (t *T) cancelContext() {
	if t.cancel != nil {
		t.cancel()
	}
}

func (t *T) markFailed() {
	t.mu.Lock()
	t.failed = true
	t.mu.Unlock()
}

func (t *T) markSkipped() {
	t.mu.Lock()
	t.skipped = true
	t.mu.Unlock()
}

func (t *T) addCleanup(f any) {
	t.mu.Lock()
	t.cleanups = append(t.cleanups, f)
	t.mu.Unlock()
}

// popCleanup removes the innermost registered cleanup. Popping rather
// than indexing a fixed length lets a cleanup register another cleanup;
// that later registration is the next one run.
func (t *T) popCleanup() (any, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := len(t.cleanups)
	if n == 0 {
		return nil, false
	}
	c := t.cleanups[n-1]
	t.cleanups[n-1] = nil
	t.cleanups = t.cleanups[:n-1]
	return c, true
}

// CleanupCount reports how many cleanup callbacks remain. The runner uses
// the count so checking progress does not copy the callback slice once per
// cleanup.
func (t *T) CleanupCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.cleanups)
}

func (t *T) appendEvent(e Event) {
	t.mu.Lock()
	t.events = append(t.events, e)
	t.mu.Unlock()
}

func (t *T) appendChild(sub *T) {
	t.mu.Lock()
	t.children = append(t.children, sub)
	t.mu.Unlock()
}

// parallelConflict is testing's own panic text.
const parallelConflict = `testing: test using t.Setenv, t.Chdir, or cryptotest.SetGlobalRandom can not use t.Parallel`

func (t *T) setParallel() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.denyParallel {
		panic(parallelConflict)
	}
	t.parallel = true
}

// checkParallel panics like testing.T.checkParallel if t or a parent
// called Parallel, and makes a later Parallel call on t panic.
func (t *T) checkParallel() {
	for p := t; p != nil; p = p.parent {
		p.mu.Lock()
		parallel := p.parallel
		p.mu.Unlock()
		if parallel {
			panic(parallelConflict)
		}
	}
	t.mu.Lock()
	t.denyParallel = true
	t.mu.Unlock()
}

func (t *T) setFinished() {
	t.mu.Lock()
	t.finished = true
	t.mu.Unlock()
}

func (t *T) isFinished() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.finished
}

// --- plain Go methods ---
//
// Script call sites never reach these — ScriptMethod answers first —
// so they exist for the reflect-driven method-set queries behind
// `testing.TB`-typed parameters (MethodSetOf on a GoValue reads the
// real method set). Their semantics are the same helpers where a
// VMCaller is not required; FailNow/SkipNow panic a hand-built Trap
// carrying the same sentinel, which asScriptPanic passes through
// unchanged, so even this unreachable path keeps Goexit semantics.

func (t *T) trapStop(skip bool) *runtime.Trap {
	if skip {
		t.markSkipped()
		return &runtime.Trap{Reason: "test skipped", Err: &stopError{t: t, skip: true}}
	}
	t.markFailed()
	return &runtime.Trap{Reason: "test failed", Err: &stopError{t: t}}
}

func (t *T) logGo(args []any, fail bool) {
	if fail {
		t.markFailed()
	}
	t.logMsg(strings.TrimSuffix(fmt.Sprintln(args...), "\n"))
}

// Log records its args like fmt.Sprintln.
func (t *T) Log(args ...any) { t.logGo(args, false) }

// Logf records a formatted message.
func (t *T) Logf(format string, args ...any) { t.logMsg(fmt.Sprintf(format, args...)) }

// Error is Log plus a test failure.
func (t *T) Error(args ...any) { t.logGo(args, true) }

// Errorf is Logf plus a test failure.
func (t *T) Errorf(format string, args ...any) {
	t.markFailed()
	t.logMsg(fmt.Sprintf(format, args...))
}

// Fail marks the test failed and lets it continue.
func (t *T) Fail() { t.markFailed() }

// FailNow marks the test failed and stops its execution.
func (t *T) FailNow() { panic(t.trapStop(false)) }

// Fatal is Error plus FailNow.
func (t *T) Fatal(args ...any) {
	t.logGo(args, true)
	panic(t.trapStop(false))
}

// Fatalf is Errorf plus FailNow.
func (t *T) Fatalf(format string, args ...any) {
	t.markFailed()
	t.logMsg(fmt.Sprintf(format, args...))
	panic(t.trapStop(false))
}

// Skip is Log plus SkipNow.
func (t *T) Skip(args ...any) {
	t.logMsg(strings.TrimSuffix(fmt.Sprintln(args...), "\n"))
	panic(t.trapStop(true))
}

// Skipf is Logf plus SkipNow.
func (t *T) Skipf(format string, args ...any) {
	t.logMsg(fmt.Sprintf(format, args...))
	panic(t.trapStop(true))
}

// SkipNow marks the test skipped and stops its execution.
func (t *T) SkipNow() { panic(t.trapStop(true)) }

// Helper exists for the method set; the script-callable path marks the
// calling script function through markHelper.
func (t *T) Helper() {}

// Cleanup registers f to run at test end (LIFO). The ScriptMethod
// path stores script func values; this reflect path — reachable only
// through method-set queries, never a script call — stores the host
// func as is.
func (t *T) Cleanup(f func()) { t.addCleanup(f) }

// TempDir creates a temporary directory removed at test end.
func (t *T) TempDir() string {
	dir, err := os.MkdirTemp("", "minigo-test-*")
	if err != nil {
		panic(&runtime.Trap{Reason: "t.TempDir: " + err.Error(), Err: err})
	}
	t.addCleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// Run runs f as a subtest. This reflect-path variant exists only to
// complete the method set — ScriptMethod answers real calls.
func (t *T) Run(name string, f func(*T)) bool {
	sub := newSub(t, t.childName(name))
	t.appendChild(sub)
	if t.suite.streams() {
		t.suite.Emit("=== RUN   " + sub.name)
	}
	start := time.Now()
	var rerr error
	func() {
		defer func() {
			if r := recover(); r != nil {
				rerr = panicErr(r)
			}
		}()
		f(sub)
	}()
	sub.SetElapsed(time.Since(start))
	if rerr != nil {
		sub.SetVerdict(Panic, rerr.Error())
		t.markFailed()
	}
	sub.setFinished()
	t.appendEvent(Event{Child: sub})
	return !FailedVerdict(sub.Verdict())
}

// Deadline reports the suite's -timeout deadline.
func (t *T) Deadline() (time.Time, bool) {
	if t.suite == nil || t.suite.Deadline.IsZero() {
		return time.Time{}, false
	}
	return t.suite.Deadline, true
}

// Context returns the suite's context.
func (t *T) Context() context.Context {
	if t.ctx != nil {
		return t.ctx
	}
	return context.Background()
}

// Parallel is a no-op: the runner is serial.
func (t *T) Parallel() { t.setParallel() }

// Setenv sets the environment variable, which the whole process shares,
// and restores it in a cleanup.
func (t *T) Setenv(key, value string) {
	t.checkParallel()
	prev, had := stdlib.LookupEnv(key)
	if err := os.Setenv(key, value); err != nil {
		t.Fatalf("cannot set environment variable: %v", err)
	}
	t.addCleanup(func() {
		if had {
			_ = os.Setenv(key, prev)
		} else {
			_ = os.Unsetenv(key)
		}
	})
}

// Chdir is chdir for a host caller, which has no engine to move.
func (t *T) Chdir(dir string) {
	panic(&runtime.Trap{Reason: "minigo test: t.Chdir cannot be called from the host"})
}

// chdir changes the working directory of the script and restores it in a
// cleanup. Like go, it sets PWD too.
func (t *T) chdir(vc runtime.VMCaller, dir string) error {
	t.checkParallel()
	if t.suite == nil || t.suite.Getwd == nil || t.suite.Chdir == nil {
		return errors.New("minigo test: t.Chdir needs os.Getwd and os.Chdir")
	}
	getwd := func() (string, error) {
		r, err := vc.Call(t.suite.Getwd, nil)
		if err != nil {
			return "", err
		}
		if res, ok := r.(*runtime.Tuple); ok && len(res.Elems) == 2 {
			return argString(res.Elems[0]), nil
		}
		return "", fmt.Errorf("os.Getwd returned %T", r)
	}
	old, err := getwd()
	if err != nil {
		return err
	}
	res, err := vc.Call(t.suite.Chdir, []runtime.Value{dir})
	if err != nil {
		return err
	}
	if err := hostbridge.HostErrOf(vc, res); err != nil {
		t.markFailed()
		t.logMsgAt(vc, err.Error())
		panic(t.trapStop(false))
	}
	if !filepath.IsAbs(dir) {
		if dir, err = getwd(); err != nil {
			return err
		}
	}
	if goruntime.GOOS != "windows" && goruntime.GOOS != "plan9" {
		t.Setenv("PWD", dir)
	}
	t.addCleanup(&runtime.BuiltinFunc{Name: "testing.Chdir.restore", Fn: func(vc runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
		res, err := vc.Call(t.suite.Chdir, []runtime.Value{old})
		if err != nil {
			return nil, err
		}
		if err := hostbridge.HostErrOf(vc, res); err != nil {
			panic(&runtime.Panic{Value: "testing.Chdir: " + err.Error()})
		}
		return runtime.NIL, nil
	}})
	return nil
}

// Attr emits an === ATTR line in -v mode.
func (t *T) Attr(key, value string) {
	if t.suite.streams() {
		t.suite.Emit(fmt.Sprintf("=== ATTR   %s %s %s", t.name, key, value))
	}
}

// Output returns a writer that lands in this test's log buffer.
func (t *T) Output() io.Writer { return outputWriter{t: t} }

// ArtifactDir creates a directory kept after the test for artifacts.
func (t *T) ArtifactDir() string {
	dir, err := os.MkdirTemp("", "minigo-artifacts-*")
	if err != nil {
		panic(&runtime.Trap{Reason: "t.ArtifactDir: " + err.Error(), Err: err})
	}
	return dir
}

// panicErr normalizes a recovered value to error.
func panicErr(r any) error {
	if e, ok := r.(error); ok {
		return e
	}
	return fmt.Errorf("panic: %v", r)
}

// --- read accessors the runner's report uses ---

// Name returns the full test name ("TestX/sub").
func (t *T) Name() string { return t.name }

// Pos returns the test function's declaration position, "file:line".
// Log lines use their script call site when the caller exposes frames;
// this declaration position remains the fallback for thin callers.
func (t *T) Pos() string { return t.pos }

// Depth returns the nesting level (top-level tests are 0).
func (t *T) Depth() int { return t.depth }

// Events returns the buffered report items in order.
func (t *T) Events() []Event {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]Event(nil), t.events...)
}

// Verdict is the finished test's classification.
func (t *T) Verdict() Verdict {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.verdict
}

// VerdictErr is the detail text for PANIC/TRAP verdicts ("" otherwise).
func (t *T) VerdictErr() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.verdictErr
}

// SetVerdict records the finished classification.
func (t *T) SetVerdict(v Verdict, detail string) {
	t.mu.Lock()
	t.verdict, t.verdictErr = v, detail
	t.mu.Unlock()
}

// Elapsed is the measured run time.
func (t *T) Elapsed() time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.elapsed
}

// SetElapsed records the measured run time.
func (t *T) SetElapsed(d time.Duration) {
	t.mu.Lock()
	t.elapsed = d
	t.mu.Unlock()
}

// Finish marks the test done: post-completion log calls trap, like go's
// "Log in goroutine after test has completed" — here the call returns
// a plain error (a trap for the script) instead of a host panic.
func (t *T) Finish() { t.setFinished() }

// Failed reports whether the test (or one of its subtests) failed.
func (t *T) Failed() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.failed
}

// Skipped reports whether the test was skipped.
func (t *T) Skipped() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.skipped
}

// MarkFailed is how a finished subtest reports back to its parent.
func (t *T) MarkFailed() { t.markFailed() }

// AddCleanup registers f to run when the test finishes (LIFO). f is
// either a script function value or a host func().
func (t *T) AddCleanup(f any) { t.addCleanup(f) }

// AppendEvent records a subtest's buffered block or a stray host log
// line under this test.
func (t *T) AppendEvent(e Event) { t.appendEvent(e) }

// Suite returns the shared runner state (used by the runner's cleanup
// builtin for the emit path).
func (t *T) Suite() *Suite { return t.suite }

// Parent returns the parent test of a subtest (nil at top level).
func (t *T) Parent() *T { return t.parent }

// --- classification ---

// stopError unwinds a test function like runtime.Goexit: it is not a
// script panic, so recover() must not see it — the builtin's error
// channel carries it up as a *runtime.Trap (unrecoverable). It names
// the T whose FailNow/SkipNow fired it, so a nested t.Run knows
// whether to swallow it (its own child) or re-raise (an ancestor's).
type stopError struct {
	t    *T
	skip bool
}

// DrainDefers marks the sentinel as runtime.Goexit-like control flow:
// the VM drains the frame's remaining defers before returning it.
func (e *stopError) DrainDefers() {}

func (e *stopError) Error() string {
	if e.skip {
		return "test skipped"
	}
	return "test failed"
}

// StopOf unwraps err for the sentinel a FailNow/SkipNow built. A nil
// result means err is an ordinary panic/trap — use errors.As(err, &se)
// on this type through the *runtime.Trap the VM wraps it in.
func StopOf(err error) (*T, bool) {
	var se *stopError
	for err != nil {
		if s, ok := err.(*stopError); ok {
			se = s
			break
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			break
		}
		err = u.Unwrap()
	}
	if se == nil {
		return nil, false
	}
	return se.t, true
}

// --- script-callable surface (ScriptMethoder) ---

// ScriptMethod implements [runtime.ScriptMethoder]: every method call
// on *T arrives here with raw script arguments.
func (t *T) ScriptMethod(name string) (func(runtime.VMCaller, []runtime.Value) (runtime.Value, error), bool) {
	switch name {
	case "Log":
		return func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			msg, err := t.suite.sprintln(vc, args)
			if err != nil {
				return nil, err
			}
			t.logMsgAt(vc, msg)
			return runtime.NIL, nil
		}, true
	case "Logf":
		return func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			s, err := t.suite.sprintf(vc, args)
			if err != nil {
				return nil, err
			}
			t.logMsgAt(vc, s)
			return runtime.NIL, nil
		}, true
	case "Error":
		return func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			msg, err := t.suite.sprintln(vc, args)
			if err != nil {
				return nil, err
			}
			t.markFailed()
			t.logMsgAt(vc, msg)
			return runtime.NIL, nil
		}, true
	case "Errorf":
		return func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			s, err := t.suite.sprintf(vc, args)
			if err != nil {
				return nil, err
			}
			t.markFailed()
			t.logMsgAt(vc, s)
			return runtime.NIL, nil
		}, true
	case "Fail":
		return func(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
			t.markFailed()
			return runtime.NIL, nil
		}, true
	case "FailNow":
		return func(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
			t.markFailed()
			return nil, &stopError{t: t}
		}, true
	case "Fatal":
		return func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			msg, err := t.suite.sprintln(vc, args)
			if err != nil {
				return nil, err
			}
			t.markFailed()
			t.logMsgAt(vc, msg)
			return nil, &stopError{t: t}
		}, true
	case "Fatalf":
		return func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			s, err := t.suite.sprintf(vc, args)
			if err != nil {
				return nil, err
			}
			t.markFailed()
			t.logMsgAt(vc, s)
			return nil, &stopError{t: t}
		}, true
	case "Skip":
		return func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			msg, err := t.suite.sprintln(vc, args)
			if err != nil {
				return nil, err
			}
			t.markSkipped()
			t.logMsgAt(vc, msg)
			return nil, &stopError{t: t, skip: true}
		}, true
	case "Skipf":
		return func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			s, err := t.suite.sprintf(vc, args)
			if err != nil {
				return nil, err
			}
			t.markSkipped()
			t.logMsgAt(vc, s)
			return nil, &stopError{t: t, skip: true}
		}, true
	case "SkipNow":
		return func(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
			t.markSkipped()
			return nil, &stopError{t: t, skip: true}
		}, true
	case "Failed":
		return func(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
			return t.Failed(), nil
		}, true
	case "Skipped":
		return func(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
			return t.Skipped(), nil
		}, true
	case "Name":
		return func(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
			return t.name, nil
		}, true
	case "Helper":
		return func(vc runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
			t.markHelper(vc)
			return runtime.NIL, nil
		}, true
	case "Cleanup":
		return func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("t.Cleanup: got %d argument(s), want 1", len(args))
			}
			if err := checkCallable(args[0]); err != nil {
				return nil, fmt.Errorf("t.Cleanup: %w", err)
			}
			t.addCleanup(args[0])
			return runtime.NIL, nil
		}, true
	case "TempDir":
		return func(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
			dir, err := os.MkdirTemp("", "minigo-test-*")
			if err != nil {
				return nil, err
			}
			t.addCleanup(func() { _ = os.RemoveAll(dir) })
			return dir, nil
		}, true
	case "Run":
		return func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("t.Run: got %d argument(s), want 2", len(args))
			}
			name := argString(args[0])
			if err := checkCallable(args[1]); err != nil {
				return nil, fmt.Errorf("t.Run: %w", err)
			}
			return t.run(vc, name, args[1])
		}, true
	case "Deadline":
		return func(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
			if t.suite == nil || t.suite.Deadline.IsZero() {
				// A boxed zero Time — scripts can still call
				// d.IsZero() like they would on a real time.Time.
				return &runtime.Tuple{Elems: []runtime.Value{&runtime.GoValue{V: time.Time{}}, false}}, nil
			}
			return &runtime.Tuple{Elems: []runtime.Value{&runtime.GoValue{V: t.suite.Deadline}, true}}, nil
		}, true
	case "Context":
		return func(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
			ctx := context.Background()
			if t.suite != nil && t.suite.Ctx != nil {
				ctx = t.suite.Ctx
			}
			return &runtime.GoValue{V: ctx}, nil
		}, true
	case "Parallel":
		return func(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
			// serial runner: recorded so a diagnostic can report it,
			// but no scheduling pauses exist to honor.
			t.setParallel()
			return runtime.NIL, nil
		}, true
	case "Setenv":
		return func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("t.Setenv: got %d argument(s), want 2", len(args))
			}
			t.Setenv(argString(args[0]), argString(args[1]))
			return runtime.NIL, nil
		}, true
	case "Chdir":
		return func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("t.Chdir: got %d argument(s), want 1", len(args))
			}
			return runtime.NIL, t.chdir(vc, argString(args[0]))
		}, true
	case "Attr":
		return func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if t.suite.streams() && len(args) == 2 {
				t.suite.Emit(fmt.Sprintf("=== ATTR   %s %s %s", t.name, argString(args[0]), argString(args[1])))
			}
			return runtime.NIL, nil
		}, true
	case "Output":
		return func(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
			return &runtime.GoValue{V: outputWriter{t: t}}, nil
		}, true
	case "ArtifactDir":
		return func(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
			dir, err := os.MkdirTemp("", "minigo-artifacts-*")
			if err != nil {
				return nil, err
			}
			return dir, nil
		}, true
	}
	return nil, false
}

// --- argument rendering ---

// argString renders one raw script value as text: untyped constants
// materialize, Named peels, cells deref.
func argString(v runtime.Value) string {
	return fmt.Sprint(hostbridge.GoNative(v))
}

// sprintln joins args like t.Log and t.Error do: as fmt.Sprintln, without
// the newline.
func (s *Suite) sprintln(vc runtime.VMCaller, args []runtime.Value) (string, error) {
	if s != nil && s.Sprintln != nil {
		v, err := vc.Call(s.Sprintln, args)
		return strings.TrimSuffix(argString(v), "\n"), err
	}
	return strings.TrimSuffix(fmt.Sprintln(nativeArgs(args)...), "\n"), nil
}

// sprintf formats like t.Logf and t.Errorf: the first arg is the format.
func (s *Suite) sprintf(vc runtime.VMCaller, args []runtime.Value) (string, error) {
	if len(args) == 0 {
		return "", fmt.Errorf("missing format argument")
	}
	if s != nil && s.Sprintf != nil {
		v, err := vc.Call(s.Sprintf, args)
		return argString(v), err
	}
	return fmt.Sprintf(argString(args[0]), nativeArgs(args[1:])...), nil
}

func nativeArgs(args []runtime.Value) []any {
	el := make([]any, len(args))
	for i, a := range args {
		el[i] = hostbridge.GoNative(a)
	}
	return el
}

// checkCallable reports whether v can be vc.Call'd — a runtime func
// value or a builtin. t.Run/t.Cleanup reject anything else with a
// readable error instead of a deep VM failure.
func checkCallable(v runtime.Value) error {
	switch runtime.Unwrap(v).(type) {
	case *runtime.Function, *runtime.Closure, *runtime.BoundMethod, *runtime.BuiltinFunc:
		return nil
	}
	return fmt.Errorf("argument is not a function (%T)", v)
}

// outputWriter adapts t.Output() to io.Writer: writes decorate into
// the test's log buffer.
type outputWriter struct{ t *T }

func (w outputWriter) Write(b []byte) (int, error) {
	w.t.logMsg(strings.TrimSuffix(string(b), "\n"))
	return len(b), nil
}

// LogLine appends one decorated log line ("pos: msg"); in -v mode it
// also streams eagerly through the suite's sink — always a single
// indent: only the buffered --- lines nest per level in go test.
func (t *T) LogLine(msg string) { t.logLineAt(t.pos, msg) }

func (t *T) logLineAt(pos, msg string) {
	line := pos + ": " + msg
	t.appendEvent(Event{Log: line})
	if t.suite.streams() {
		t.suite.Emit("    " + line)
	}
}

// streams reports whether log lines go out as they are written. A nil s is
// that of a testing.T that code made itself, as test doubles do.
func (s *Suite) streams() bool { return s != nil && s.Verbose && s.Emit != nil }

// markHelper records the script function now invoking t.Helper. Like
// testing.T, the mark belongs to the function rather than one activation.
func (t *T) markHelper(vc runtime.VMCaller) {
	cf, ok := vc.(runtime.CallerFramer)
	if !ok {
		return
	}
	for fr := range cf.CallerFrames() {
		t.mu.Lock()
		if t.helpers == nil {
			t.helpers = map[*runtime.Function]bool{}
		}
		t.helpers[fr.Func] = true
		t.mu.Unlock()
		return // the innermost one
	}
}

func (t *T) isHelper(fn *runtime.Function) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.helpers[fn]
}

// callPosition resolves the script call site of the facade method through
// the caller's optional frame capability, eliding functions marked by
// t.Helper. It falls back to the innermost position capability and then to
// the test declaration position for thin callers and host-only uses.
func (t *T) callPosition(vc runtime.VMCaller) string {
	if cf, ok := vc.(runtime.CallerFramer); ok {
		for fr := range cf.CallerFrames() {
			if fr.Func != nil && t.isHelper(fr.Func) {
				continue
			}
			dir := ""
			if fr.Func != nil && fr.Func.Pkg != nil {
				dir = fr.Func.Pkg.Dir
			}
			if pos := formatPosition(fr.Position, dir); pos != "" {
				return pos
			}
		}
	}
	if cp, ok := vc.(runtime.CallerPositioner); ok {
		if pos, ok := cp.CallerPosition(); ok {
			if spelled := formatPosition(pos, ""); spelled != "" {
				return spelled
			}
		}
	}
	return t.pos
}

func formatPosition(pos token.Position, dir string) string {
	if pos.Filename == "" || pos.Line <= 0 {
		return ""
	}
	file := pos.Filename
	if dir != "" {
		if rel, err := filepath.Rel(dir, file); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			file = filepath.ToSlash(rel)
		}
	}
	return fmt.Sprintf("%s:%d", filepath.ToSlash(file), pos.Line)
}

// logMsg appends one log entry at the test declaration position; script
// method calls use logMsgAt so their own call site decorates the line.
func (t *T) logMsg(msg string) { t.logMsgAt(nil, msg) }

// logMsgAt appends one log entry; logging after Finish is the go test
// "Log in goroutine after test has completed" error.
func (t *T) logMsgAt(vc runtime.VMCaller, msg string) {
	pos := t.callPosition(vc)
	if t.isFinished() {
		// post-finish logs have nowhere to go: record under the test
		// anyway so the suite keeps them visible rather than dropping.
		t.appendEvent(Event{Log: pos + ": " + msg})
		return
	}
	t.logLineAt(pos, msg)
}

// APIType is the type reflect reports for t.
func (t *T) APIType() reflect.Type { return reflect.TypeFor[*testing.T]() }
