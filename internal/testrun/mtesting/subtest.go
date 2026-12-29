package mtesting

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/podhmo/minigo/internal/runtime"
)

// run implements t.Run: a subtest f(t *testing.T) invoked through the
// caller's VM. The returned bool is Go's Run result — whether the
// subtest passed.
func (t *T) run(vc runtime.VMCaller, name string, f runtime.Value) (runtime.Value, error) {
	if t.suite.Stop() {
		return true, nil
	}
	sub := newSub(t, t.childName(name))
	if !t.suite.MatchFullName(sub.name) {
		// filtered out by -run: the subtest is discarded — go test
		// reports neither the RUN line nor a verdict for it.
		return true, nil
	}
	t.appendChild(sub)
	if t.suite.streams() {
		t.suite.Emit("=== RUN   " + sub.name)
	}
	start := time.Now()
	pop := pushRunner(vc)
	_, err := vc.Call(f, []runtime.Value{&runtime.GoValue{V: sub}})
	pop()
	sub.SetElapsed(time.Since(start))
	sub.cancelContext()
	if rerr := t.classifyErr(sub, err); rerr != nil {
		// a stopError for an ancestor keeps unwinding toward its own
		// level; the aborted subtest is recorded as a trap.
		sub.setFinished()
		t.markFailed()
		t.appendEvent(Event{Child: sub})
		return nil, rerr
	}
	cerr := runCleanups(vc, sub)
	if cerr != nil {
		if st, ok := StopOf(cerr); ok && st != sub {
			// a cleanup called an ancestor's FailNow — propagate it.
			sub.setFinished()
			t.markFailed()
			t.appendEvent(Event{Child: sub})
			return nil, cerr
		}
	}
	if sub.Verdict() != Panic && sub.Verdict() != Trap {
		// Re-evaluate even when cleanup returned nil: t.Error/t.Fatal
		// inside cleanup must change a PASS body into FAIL.
		t.classifyErr(sub, cerr)
	}
	sub.setFinished()
	if FailedVerdict(sub.Verdict()) {
		t.markFailed()
		if t.suite.FailFast {
			t.suite.Halt()
		}
	}
	t.appendEvent(Event{Child: sub})
	return !FailedVerdict(sub.Verdict()), nil
}

// classifyErr folds a finished call's error into the subtest's verdict.
// It returns the error itself when it is a stopError aimed at another
// test — that sentinel belongs to an ancestor's unwinding and must
// re-raise, not be swallowed as this child's own FailNow.
func (t *T) classifyErr(sub *T, err error) error {
	if err == nil {
		sub.SetVerdict(flagsVerdict(sub), "")
		return nil
	}
	if st, ok := StopOf(err); ok {
		if st == sub {
			// the subtest's own FailNow/SkipNow: flags carry it.
			sub.SetVerdict(flagsVerdict(sub), "")
			return nil
		}
		sub.SetVerdict(Trap, err.Error())
		return err
	}
	if _, ok := err.(*runtime.Panic); ok {
		sub.SetVerdict(Panic, err.Error())
		return nil
	}
	sub.SetVerdict(Trap, err.Error())
	return nil
}

// childName rewrites and deduplicates a subtest name under t the way the
// matcher of the testing package does: a repeated name gets a "#01" suffix,
// and an empty one "#00". An explicit "a#01" steps aside when that suffix
// was already given to a second "a".
func (t *T) childName(name string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	name = rewriteName(name)
	for {
		n := t.used[name]
		t.used[name] = n + 1
		if n == 0 && name != "" {
			if prefix, nn, ok := cutSubtestNumber(name); ok && nn < t.used[prefix] {
				continue
			}
			return t.name + "/" + name
		}
		numbered := fmt.Sprintf("%s#%02d", name, n)
		if t.used[numbered] == 0 {
			return t.name + "/" + numbered
		}
	}
}

// cutSubtestNumber splits a name that ends like a deduplicated one, "a#01".
func cutSubtestNumber(name string) (prefix string, n int, ok bool) {
	i := strings.LastIndexByte(name, '#')
	if i < 0 {
		return "", 0, false
	}
	prefix = name[:i]
	n, err := strconv.Atoi(name[i+1:])
	if err != nil || n < 0 || fmt.Sprintf("%s#%02d", prefix, n) != name || n == 0 && prefix != "" {
		return "", 0, false
	}
	return prefix, n, true
}

// rewriteName replaces white space by underscores and escapes characters
// that do not print.
func rewriteName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case unicode.IsSpace(r):
			b.WriteByte('_')
		case !strconv.IsPrint(r):
			q := strconv.QuoteRune(r)
			b.WriteString(q[1 : len(q)-1])
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// flagsVerdict classifies a normally returned test function from its
// flags (Skip marks before the test body's own work when SkipNow
// unwound).
func flagsVerdict(t *T) Verdict {
	switch {
	case t.Failed():
		return Fail
	case t.Skipped():
		return Skip
	default:
		return Pass
	}
}

// runCleanups runs t's registered cleanups in LIFO order, the way
// tRunner runs them on the way out. Host func()s run directly; script
// function values run through vc.Call. Once vc's process has ended — a
// timeout, or a panic on another goroutine — script cleanups return
// without running and only the host ones, such as TempDir's, take effect.
func runCleanups(vc runtime.VMCaller, t *T) error {
	var first error
	for {
		err, ok := runOneCleanup(vc, t)
		if !ok {
			return first
		}
		if err != nil {
			if st, stop := StopOf(err); stop && st == t {
				// cleanup's own FailNow/SkipNow — flags already set.
				continue
			}
			if first == nil {
				first = err
			}
		}
	}
}

// runOneCleanup pops and invokes the innermost cleanup. The bool is
// false when none remain.
func runOneCleanup(vc runtime.VMCaller, t *T) (error, bool) {
	c, ok := t.popCleanup()
	if !ok {
		return nil, false
	}
	var err error
	if h, isHost := c.(func()); isHost {
		err = safeHostCall(h)
	} else {
		err = callCatching(vc, c, nil)
	}
	return err, true
}

// safeHostCall runs a host cleanup func, reporting a Go panic as the
// error a script panic would surface as.
func safeHostCall(f func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(error); ok {
				err = e
			} else {
				err = fmt.Errorf("panic: %v", r)
			}
		}
	}()
	f()
	return nil
}

// Queue hands top-level tests to the bound __run, which sends on Done after
// each one and returns when Tests is closed.
type Queue struct {
	Tests chan *TopTest
	Done  chan struct{}

	// Ended is set before __run returns if the process ended on its own
	// while the tests ran.
	Ended bool

	// Main, if not nil, is called in place of running the tests, which wait
	// for its m.Run.
	Main  *Main
	Ready chan struct{} // closed by m.Run
	Code  int           // what m.Run returned
}

// Main is a TestMain.
type Main struct {
	Pkgs []*runtime.Package // the packages under test; initialized before the call
	Fn   runtime.Value
}

// initPackages initializes the packages under test, both the package and
// its external test package, before any code of a test runs: a test may
// change what the init functions of the other one need.
func initPackages(vc runtime.VMCaller, pkgs []*runtime.Package) error {
	for _, p := range pkgs {
		err := runtime.EnsureReadyRun(p, func(fn *runtime.Function) error {
			_, err := vc.Call(fn, nil)
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// runTests runs the tests of q until its Tests is closed or the process
// ends. It returns the exit code of go's m.Run.
func (q *Queue) runTests(vc runtime.VMCaller) (code int) {
	ended := func() bool {
		pc, ok := vc.(runtime.ProcessCaller)
		return ok && pc.ProcessEnded()
	}
	for tt := range q.Tests {
		if ended() {
			break
		}
		tt.Started = true
		tt.run(vc)
		if ended() {
			break // the runner learns why from the Engine.Call
		}
		if tt.InitErr != nil || FailedVerdict(tt.T.Verdict()) {
			code = 1
		}
		q.Done <- struct{}{}
	}
	q.Ended = ended()
	return code
}

// runMain initializes the package of TestMain and calls it.
func (q *Queue) runMain(vc runtime.VMCaller) error {
	if err := initPackages(vc, q.Main.Pkgs); err != nil {
		return err
	}
	_, err := vc.Call(q.Main.Fn, []runtime.Value{&runtime.GoValue{V: &M{queue: q}}})
	return err
}

// NewQueue returns a Queue. Done has room for one test, so that a process
// that ends just after a test does not wait for the runner.
func NewQueue() *Queue {
	return &Queue{Tests: make(chan *TopTest), Done: make(chan struct{}, 1), Ready: make(chan struct{})}
}

// ErrExitZero is how a test that calls os.Exit(0) fails. The process ends
// without an error then, but the test did not finish.
var ErrExitZero = errors.New("unexpected call to os.Exit(0) during test")

// TopTest is one top-level test for the bound __run to execute.
type TopTest struct {
	T    *T
	Pkgs []*runtime.Package // the packages under test; initialized before the test runs
	Fn   runtime.Value

	// Started is set once the process, still alive, takes the test.
	Started bool

	// InitErr is how initializing Pkgs failed; the test then did not run.
	InitErr error
}

// run executes the test and then its cleanups in vc's process, and sets
// the verdict. Goroutines the body left running still serve the cleanups:
// closing an httptest.Server waits for its connection goroutines.
func (tt *TopTest) run(vc runtime.VMCaller) {
	t := tt.T
	if tt.InitErr = initPackages(vc, tt.Pkgs); tt.InitErr != nil {
		return
	}
	start := time.Now()
	pop := pushRunner(vc)
	err := callCatching(vc, tt.Fn, []runtime.Value{&runtime.GoValue{V: t}})
	pop()
	if pc, ok := vc.(runtime.ProcessCaller); ok && err == nil && pc.ProcessEnded() {
		err = ErrExitZero
	}
	t.SetElapsed(time.Since(start))
	t.cancelContext()
	_ = t.classifyErr(t, err)
	cerr := runCleanups(vc, t)
	// A cleanup failure after a dead test keeps the body's PANIC/TRAP.
	// Otherwise re-evaluate the flags even when the cleanups returned nil:
	// t.Error/t.Fatal inside a cleanup must change a PASS body into FAIL.
	if v := t.Verdict(); v != Panic && v != Trap {
		_ = t.classifyErr(t, cerr)
	}
}

// pushRunner makes runtime.Callers see the test called next at the bottom of
// a goroutine, below testing.tRunner, until pop.
func pushRunner(vc runtime.VMCaller) (pop func()) {
	if r, ok := vc.(runtime.StackRooter); ok {
		return r.PushStackRoot(runtime.CallSite{
			Name: "testing.tRunner",
			// the line of the call differs between go releases
			File: "testing/testing.go", Line: 1,
		})
	}
	return func() {}
}

// callCatching calls f so that its panic does not end the process: a
// top-level test has no script frame below it, where a panic is fatal.
func callCatching(vc runtime.VMCaller, f runtime.Value, args []runtime.Value) error {
	call := vc.Call
	if cc, ok := vc.(runtime.CatchCaller); ok {
		call = cc.CallCatching
	}
	_, err := call(f, args)
	return err
}
