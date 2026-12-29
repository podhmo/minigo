package testrun_test

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/internal/testrun"
)

// run executes `minigo test` on a testdata fixture and returns the
// report text with volatile durations normalized to 0.00s.
func run(t *testing.T, dir string, mutate func(*testrun.Options)) (string, error) {
	t.Helper()
	var buf bytes.Buffer
	o := testrun.Options{Dir: dir, Out: &buf, Count: 1}
	if mutate != nil {
		mutate(&o)
	}
	err := testrun.Run(context.Background(), o)
	return normalizeDur(buf.String()), err
}

var durRe = regexp.MustCompile(`\d+\.\d+s`)

func normalizeDur(s string) string {
	return durRe.ReplaceAllString(s, "0.00s")
}

func TestTimeoutLoopDoesNotStopIsolatedSuite(t *testing.T) {
	got, err := run(t, "testdata/timeoutloop", func(o *testrun.Options) {
		o.Verbose = true
		o.Isolate = true
		o.TestTimeout = 20 * time.Millisecond
	})
	if !errors.Is(err, testrun.ErrFailed) {
		t.Fatalf("Run err = %v, want ErrFailed", err)
	}
	for _, want := range []string{"--- TRAP: TestLoop", "--- TRAP: TestSleep", "test timed out", "--- PASS: TestAfter"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
}

// TestTimeoutHostRead: a test blocked in a host call is left behind when its
// time is up.
func TestTimeoutHostRead(t *testing.T) {
	got, err := run(t, "testdata/timeoutread", func(o *testrun.Options) {
		o.Verbose = true
		o.TestTimeout = 20 * time.Millisecond
	})
	if !errors.Is(err, testrun.ErrFailed) {
		t.Fatalf("Run err = %v, want ErrFailed", err)
	}
	for _, want := range []string{"--- TRAP: TestRead", "test timed out", "--- PASS: TestAfter"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
}

func TestTimeoutInitDoesNotStopIsolatedSuite(t *testing.T) {
	got, err := run(t, "testdata/timeoutinit", func(o *testrun.Options) {
		o.Verbose = true
		o.Isolate = true
		o.TestTimeout = 20 * time.Millisecond
	})
	if !errors.Is(err, testrun.ErrFailed) {
		t.Fatalf("Run err = %v, want ErrFailed", err)
	}
	for _, want := range []string{"--- TRAP: TestA", "--- TRAP: TestB"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
}

func TestPass(t *testing.T) {
	got, err := run(t, "testdata/pass", func(o *testrun.Options) { o.Verbose = true })
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := `=== RUN   TestAdd
--- PASS: TestAdd (0.00s)
=== RUN   TestLog
    pass_test.go:12: greeting: hello
--- PASS: TestLog (0.00s)
=== RUN   TestSkip
    pass_test.go:16: not today
--- SKIP: TestSkip (0.00s)
=== RUN   TestSub
=== RUN   TestSub/alpha
    pass_test.go:21: inside alpha
=== RUN   TestSub/beta
--- PASS: TestSub (0.00s)
    --- PASS: TestSub/alpha (0.00s)
    --- PASS: TestSub/beta (0.00s)
=== RUN   TestCleanup
    pass_test.go:32: body ran
    pass_test.go:31: cleanup ran
--- PASS: TestCleanup (0.00s)
PASS
ok  	github.com/podhmo/minigo/internal/testrun/testdata/pass	0.00s
`
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("output mismatch (-want +got):\n%s", diff)
	}
}

func TestInternalTest(t *testing.T) {
	if got, err := run(t, "testdata/internaltest", nil); err != nil {
		t.Fatalf("Run: %v\n%s", err, got)
	}
}

func TestOwnT(t *testing.T) {
	got, err := run(t, "testdata/ownt", func(o *testrun.Options) { o.Verbose = true })
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, got)
	}
	want := `=== RUN   TestOwnT
--- PASS: TestOwnT (0.00s)
=== RUN   TestSkipInReflectCall
    own_test.go:31: from reflect
--- SKIP: TestSkipInReflectCall (0.00s)
=== RUN   TestAllocsPerRun
--- PASS: TestAllocsPerRun (0.00s)
PASS
ok  	github.com/podhmo/minigo/internal/testrun/testdata/ownt	0.00s
`
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("output mismatch (-want +got):\n%s", diff)
	}
}

func TestSetenv(t *testing.T) {
	if got, err := run(t, "testdata/setenv", nil); err != nil {
		t.Fatalf("Run: %v\n%s", err, got)
	}
}

func TestChdir(t *testing.T) {
	for _, isolate := range []bool{false, true} {
		if got, err := run(t, "testdata/chdir", func(o *testrun.Options) { o.Isolate = isolate }); err != nil {
			t.Errorf("Run with isolate=%v: %v\n%s", isolate, err, got)
		}
	}
}

func TestHelperCallPosition(t *testing.T) {
	got, err := run(t, "testdata/helper", func(o *testrun.Options) { o.Verbose = true })
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := `=== RUN   TestHelper
    helper_test.go:11: from helper
--- PASS: TestHelper (0.00s)
=== RUN   TestHelperInterface
    helper_test.go:20: from iface helper
--- PASS: TestHelperInterface (0.00s)
PASS
ok  	github.com/podhmo/minigo/internal/testrun/testdata/helper	0.00s
`
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("output mismatch (-want +got):\n%s", diff)
	}
}

// want is go test -v's own output.
func TestLogFormat(t *testing.T) {
	got, err := run(t, "testdata/logformat", func(o *testrun.Options) { o.Verbose = true })
	if !errors.Is(err, testrun.ErrFailed) {
		t.Fatalf("Run err = %v, want ErrFailed", err)
	}
	want := `=== RUN   TestFormat
    logformat_test.go:22: {1 [a] <nil> map[x:1]} {X:1 Tags:[a] next:<nil> m:map[x:1]} logformat.point
    logformat_test.go:23: logformat.point{X:1, Tags:[]string{"a"}, next:(*logformat.point)(nil), m:map[string]int{"x":1}}
    logformat_test.go:24: high 2 ["a"]    3.142|ab   |
    logformat_test.go:25: {1 [a] <nil> map[x:1]} &{1 [a] <nil> map[x:1]} high e <nil> 1s [high] [1 2]
    logformat_test.go:28: <nil> <nil> {V:{X:1 Tags:[a] next:<nil> m:map[x:1]}}
    logformat_test.go:30: {1 [a] <nil> map[x:1]}|high
    logformat_test.go:31: {1 [a] <nil> map[x:1]} high
    logformat_test.go:32: 
    logformat_test.go:33: {1 [a] <nil> map[x:1]}
    logformat_test.go:34: got {1 [a] <nil> map[x:1]}, want high
    logformat_test.go:35: high
--- FAIL: TestFormat (0.00s)
=== RUN   TestSkip
    logformat_test.go:38: high
--- SKIP: TestSkip (0.00s)
FAIL
FAIL	github.com/podhmo/minigo/internal/testrun/testdata/logformat	0.00s
`
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("output mismatch (-want +got):\n%s", diff)
	}
}

// A denied dependency of fmt's source does not fail a test that only logs.
func TestLogWithDeniedFmtDependency(t *testing.T) {
	got, err := run(t, "testdata/helper", func(o *testrun.Options) {
		o.Verbose = true
		o.Modes = map[string]minigo.PackageMode{"fmt": minigo.ModeSource, "sync": minigo.ModeDeny}
	})
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, got)
	}
	if !strings.Contains(got, "helper_test.go:11: from helper\n") {
		t.Errorf("the log line is missing:\n%s", got)
	}
}

func TestFail(t *testing.T) {
	got, err := run(t, "testdata/fail", func(o *testrun.Options) { o.Verbose = true })
	if !errors.Is(err, testrun.ErrFailed) {
		t.Fatalf("Run err = %v, want ErrFailed", err)
	}
	want := `=== RUN   TestFail
    fail_test.go:6: this one fails
--- FAIL: TestFail (0.00s)
=== RUN   TestOK
--- PASS: TestOK (0.00s)
FAIL
FAIL	github.com/podhmo/minigo/internal/testrun/testdata/fail	0.00s
`
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("output mismatch (-want +got):\n%s", diff)
	}
}

func TestFailQuiet(t *testing.T) {
	// without -v only the failing test's buffered block prints.
	got, err := run(t, "testdata/fail", nil)
	if !errors.Is(err, testrun.ErrFailed) {
		t.Fatalf("Run err = %v, want ErrFailed", err)
	}
	want := `--- FAIL: TestFail (0.00s)
    fail_test.go:6: this one fails
FAIL
FAIL	github.com/podhmo/minigo/internal/testrun/testdata/fail	0.00s
`
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("output mismatch (-want +got):\n%s", diff)
	}
}

func TestRunFilter(t *testing.T) {
	got, err := run(t, "testdata/pass", func(o *testrun.Options) {
		o.Verbose = true
		o.Run = "TestSub/beta"
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := `=== RUN   TestSub
=== RUN   TestSub/beta
--- PASS: TestSub (0.00s)
    --- PASS: TestSub/beta (0.00s)
PASS
ok  	github.com/podhmo/minigo/internal/testrun/testdata/pass	0.00s
`
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("output mismatch (-want +got):\n%s", diff)
	}
}

func TestRunFilterNoMatch(t *testing.T) {
	got, err := run(t, "testdata/pass", func(o *testrun.Options) {
		o.Verbose = true
		o.Run = "TestNothingMatches"
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(got, "no tests to run") {
		t.Errorf("want no-tests warning, got:\n%s", got)
	}
}

func TestCount(t *testing.T) {
	got, err := run(t, "testdata/pass", func(o *testrun.Options) {
		o.Verbose = true
		o.Run = "TestAdd"
		o.Count = 2
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := `=== RUN   TestAdd
--- PASS: TestAdd (0.00s)
=== RUN   TestAdd
--- PASS: TestAdd (0.00s)
PASS
ok  	github.com/podhmo/minigo/internal/testrun/testdata/pass	0.00s
`
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("output mismatch (-want +got):\n%s", diff)
	}
}

func TestTagged(t *testing.T) {
	got, err := run(t, "testdata/tagged", func(o *testrun.Options) {
		o.Verbose = true
		o.Tagged = "special"
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := `=== RUN   TestGated
    special_test.go:8: only built and run under --tagged special
--- PASS: TestGated (0.00s)
=== RUN   TestAlways
    minigo test: excluded from the run set by --tagged special
--- SKIP: TestAlways (0.00s)
PASS
ok  	github.com/podhmo/minigo/internal/testrun/testdata/tagged	0.00s
`
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("output mismatch (-want +got):\n%s", diff)
	}
}

func TestTaggedFileAbsent(t *testing.T) {
	// without --tagged/--tags the build-tag-gated file is not even
	// built — only the untagged test runs.
	got, err := run(t, "testdata/tagged", func(o *testrun.Options) { o.Verbose = true })
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if strings.Contains(got, "TestGated") {
		t.Errorf("gated test ran without its tag:\n%s", got)
	}
}

func TestUnsupported(t *testing.T) {
	got, err := run(t, "testdata/unsupport", func(o *testrun.Options) { o.Verbose = true })
	if !errors.Is(err, testrun.ErrFailed) {
		t.Fatalf("Run err = %v, want ErrFailed", err)
	}
	for _, want := range []string{
		"fuzz target: FuzzV is not supported",
		"TestBadShape has a signature minigo test does not run",
		"TestTwoParams has a signature minigo test does not run",
		"--- PASS: TestFine",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "ExampleV") {
		t.Errorf("an example without // Output: was reported:\n%s", got)
	}
}

func TestExampleOutputUnsupported(t *testing.T) {
	got, err := run(t, "testdata/exampleout", func(o *testrun.Options) { o.Verbose = true })
	if !errors.Is(err, testrun.ErrFailed) {
		t.Fatalf("Run err = %v, want ErrFailed", err)
	}
	for name, runs := range map[string]bool{"ExampleP": true, "ExampleLower": true, "ExampleNotLast": false} {
		if strings.Contains(got, "example: "+name+" is not supported") != runs {
			t.Errorf("%s reported = %t, want %t:\n%s", name, !runs, runs, got)
		}
	}
	if !strings.Contains(got, "--- PASS: TestOk") {
		t.Errorf("the test beside the example did not run:\n%s", got)
	}
}

func TestTestOnlyDir(t *testing.T) {
	got, err := run(t, "testdata/testonly", func(o *testrun.Options) { o.Verbose = true })
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, got)
	}
	for _, want := range []string{
		"--- PASS: TestAlone",
		"ok  \tgithub.com/podhmo/minigo/internal/testrun/testdata/testonly",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
}

func TestCgoSkipped(t *testing.T) {
	got, err := run(t, "testdata/cgotest", func(o *testrun.Options) { o.Verbose = true })
	if !errors.Is(err, testrun.ErrFailed) {
		t.Fatalf("Run err = %v, want ErrFailed", err)
	}
	if !strings.Contains(got, `imports "C"`) {
		t.Errorf("output missing cgo-skip report:\n%s", got)
	}
}

func TestTestMain(t *testing.T) {
	got, err := run(t, "testdata/testmain", func(o *testrun.Options) { o.Verbose = true })
	if err != nil {
		t.Fatalf("Run err = %v, want nil; output:\n%s", err, got)
	}
	at := 0
	for _, want := range []string{
		"setup\n", "--- PASS: TestReady", "--- SKIP: TestSkipped", "teardown 0\n", "ok  \t",
	} {
		i := strings.Index(got[at:], want)
		if i < 0 {
			t.Fatalf("output lacks %q after what precedes it:\n%s", want, got)
		}
		at += i
	}
}

// The code TestMain exits with decides, even when every test passed.
func TestTestMainExitCode(t *testing.T) {
	got, err := run(t, "testdata/testmainexit", func(o *testrun.Options) { o.Verbose = true })
	if !errors.Is(err, testrun.ErrFailed) {
		t.Fatalf("Run err = %v, want ErrFailed", err)
	}
	for _, want := range []string{"--- PASS: TestPasses", "TestMain: exit status 3"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
}

// testing/synctest needs a scheduler with fake time. Doing nothing in its
// place would report tests as passed that never ran.
func TestSynctestTraps(t *testing.T) {
	got, err := run(t, "testdata/synctest", func(o *testrun.Options) { o.Verbose = true })
	if !errors.Is(err, testrun.ErrFailed) {
		t.Fatalf("Run err = %v, want ErrFailed", err)
	}
	if want := "--- TRAP: TestBubble"; !strings.Contains(got, want) {
		t.Errorf("output missing %q:\n%s", want, got)
	}
}

func TestExternalPackage(t *testing.T) {
	const pkg = "github.com/podhmo/minigo/internal/testrun/testdata/external"
	report := func(externalV string) string {
		return `=== RUN   TestSame
    int_test.go:5: internal 1
--- PASS: TestSame (0.00s)
=== RUN   TestInternalSets
--- PASS: TestInternalSets (0.00s)
=== RUN   TestSame
    ext_test.go:12: external ` + externalV + `
--- PASS: TestSame (0.00s)
=== RUN   TestVariant
--- PASS: TestVariant (0.00s)
PASS
ok  	` + pkg + `	0.00s
`
	}
	for _, tt := range []struct {
		name    string
		isolate bool
		want    string
	}{
		{"shared", false, report("5")}, // the internal test's write is visible, as in go test
		{"isolate", true, report("1")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := run(t, "testdata/external", func(o *testrun.Options) {
				o.Verbose = true
				o.Isolate = tt.isolate
			})
			if err != nil {
				t.Errorf("Run: %v", err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("output mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestExternalInitOrder: the external test package is initialized before
// the first test, not when its own tests come.
func TestExternalInitOrder(t *testing.T) {
	if got, err := run(t, "testdata/initorder", nil); err != nil {
		t.Errorf("Run: %v\n%s", err, got)
	}
}

// TestExternalPackageStd: utf16.MaxRune is declared in export_test.go.
func TestExternalPackageStd(t *testing.T) {
	goroot, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Skipf("go env GOROOT: %v", err)
	}
	dir := filepath.Join(strings.TrimSpace(string(goroot)), "src", "unicode", "utf16")
	got, _ := run(t, dir, func(o *testrun.Options) {
		o.Verbose = true
		o.Run = "^TestConstants$"
	})
	if !strings.Contains(got, "--- PASS: TestConstants") {
		t.Errorf("the test did not pass:\n%s", got)
	}
}

func TestExternalPackageOnly(t *testing.T) {
	got, err := run(t, "testdata/externalonly", func(o *testrun.Options) { o.Verbose = true })
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, got)
	}
	if !strings.Contains(got, "--- PASS: TestOnly") ||
		!strings.Contains(got, "ok  \tgithub.com/podhmo/minigo/internal/testrun/testdata/externalonly\t") {
		t.Errorf("external-only directory did not run:\n%s", got)
	}
}

func TestExternalPackageFail(t *testing.T) {
	got, err := run(t, "testdata/externalfail", nil)
	if !errors.Is(err, testrun.ErrFailed) {
		t.Fatalf("Run err = %v, want ErrFailed", err)
	}
	want := `--- FAIL: TestFails (0.00s)
    f_test.go:5: boom
FAIL
FAIL	github.com/podhmo/minigo/internal/testrun/testdata/externalfail	0.00s
`
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("output mismatch (-want +got):\n%s", diff)
	}
}

func TestPanic(t *testing.T) {
	got, err := run(t, "testdata/panic", func(o *testrun.Options) { o.Verbose = true })
	if !errors.Is(err, testrun.ErrFailed) {
		t.Fatalf("Run err = %v, want ErrFailed", err)
	}
	for _, want := range []string{"--- PANIC: TestBoom", "panic: kaboom", "at ./testdata/panic/panic_test.go:", "--- PASS: TestAfter", "FAIL\t"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
}

func TestFullTraceSurvivesScriptUnsetenv(t *testing.T) {
	t.Setenv("MINIGO_TRACEBACK", "")
	modes := map[string]minigo.PackageMode{"strings": minigo.ModeSource}
	folded, err := run(t, "testdata/stdtrace", func(o *testrun.Options) { o.Modes = modes })
	if !errors.Is(err, testrun.ErrFailed) {
		t.Fatalf("Run err = %v, want ErrFailed", err)
	}
	if !strings.Contains(folded, "... 2 frames in strings ...") || strings.Contains(folded, "/strings/strings.go") {
		t.Errorf("default trace did not fold interpreted stdlib frames:\n%s", folded)
	}
	full, err := run(t, "testdata/stdtrace", func(o *testrun.Options) {
		o.Modes = modes
		o.FullTrace = true
	})
	if !errors.Is(err, testrun.ErrFailed) {
		t.Fatalf("Run err = %v, want ErrFailed", err)
	}
	if !strings.Contains(full, "/strings/strings.go") {
		t.Errorf("FullTrace did not survive script unsetenv:\n%s", full)
	}

	t.Setenv("MINIGO_TRACEBACK", "all")
	envFull, err := run(t, "testdata/stdtrace", func(o *testrun.Options) { o.Modes = modes })
	if !errors.Is(err, testrun.ErrFailed) {
		t.Fatalf("Run err = %v, want ErrFailed", err)
	}
	if !strings.Contains(envFull, "/strings/strings.go") {
		t.Errorf("MINIGO_TRACEBACK=all did not survive script unsetenv:\n%s", envFull)
	}
}

func TestFailFast(t *testing.T) {
	got, err := run(t, "testdata/ffast", func(o *testrun.Options) {
		o.Verbose = true
		o.FailFast = true
	})
	if !errors.Is(err, testrun.ErrFailed) {
		t.Fatalf("Run err = %v, want ErrFailed", err)
	}
	want := `=== RUN   TestA
    ffast_test.go:5: first fails
--- FAIL: TestA (0.00s)
FAIL
FAIL	github.com/podhmo/minigo/internal/testrun/testdata/ffast	0.00s
`
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("output mismatch (-want +got):\n%s", diff)
	}
}

func TestNoTests(t *testing.T) {
	got, err := run(t, "testdata/notests", nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(got, "testing: warning: no tests to run") || !strings.Contains(got, "ok  ") {
		t.Errorf("want no-tests warning + ok trailer, got:\n%s", got)
	}
}

func TestFlags(t *testing.T) {
	got, err := run(t, "testdata/flags", func(o *testrun.Options) { o.Verbose = true })
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, got)
	}
	if strings.Contains(got, "FAIL") {
		t.Errorf("unexpected FAIL:\n%s", got)
	}
}

func TestShort(t *testing.T) {
	got, err := run(t, "testdata/flags", func(o *testrun.Options) {
		o.Verbose = true
		o.Short = true
	})
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, got)
	}
	if !strings.Contains(got, "--- SKIP: TestShort") {
		t.Errorf("TestShort did not honor -short:\n%s", got)
	}
}

func TestReviewVerdictSemantics(t *testing.T) {
	got, err := run(t, "testdata/reviewsem", func(o *testrun.Options) { o.Verbose = true })
	if !errors.Is(err, testrun.ErrFailed) {
		t.Fatalf("Run err = %v, want ErrFailed", err)
	}
	for _, want := range []string{
		"--- FAIL: TestErrorThenSkip",
		"--- FAIL: TestCleanupError",
		"--- FAIL: TestSubCleanupError",
		"--- FAIL: TestSubCleanupError/child",
		"--- PASS: TestSkippedSubtestResult",
		"--- SKIP: TestSkippedSubtestResult/skip",
		"--- FAIL: TestDeferFatalDrainsDefers",
		"outer defer ran",
		"--- PANIC: TestCleanupPanicDrains",
		"--- PANIC: TestDeferSkipDoesNotHidePanic",
		"--- PANIC: TestCleanupSkipDoesNotHidePanic",
		"--- SKIP: TestRestoredOuterPanicDoesNotCancelSkip",
		"helper cleanup",
		"inner cleanup ran",
		"outer cleanup ran",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "--- SKIP: TestErrorThenSkip") {
		t.Errorf("failure-then-skip was reported as skip:\n%s", got)
	}
}

func TestIsolatePackageState(t *testing.T) {
	shared, sharedErr := run(t, "testdata/isolate", func(o *testrun.Options) { o.Verbose = true })
	if !errors.Is(sharedErr, testrun.ErrFailed) {
		t.Fatalf("shared Run err = %v, want ErrFailed\n%s", sharedErr, shared)
	}
	isolated, err := run(t, "testdata/isolate", func(o *testrun.Options) {
		o.Verbose = true
		o.Isolate = true
	})
	if err != nil {
		t.Fatalf("isolated Run: %v\n%s", err, isolated)
	}
	if !strings.Contains(isolated, "--- PASS: TestBexpectsFreshState") {
		t.Errorf("isolated test did not pass:\n%s", isolated)
	}
}

func TestSlashInSubtestNameFilter(t *testing.T) {
	got, err := run(t, "testdata/reviewsem", func(o *testrun.Options) {
		o.Verbose = true
		o.Run = "TestZones/America/New_York"
	})
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, got)
	}
	for _, want := range []string{
		"=== RUN   TestZones/America/New_York",
		"--- PASS: TestZones",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
}

func TestTaggedOnlyDirectory(t *testing.T) {
	got, err := run(t, "testdata/tagonly", func(o *testrun.Options) {
		o.Verbose = true
		o.Tagged = "special"
	})
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, got)
	}
	if !strings.Contains(got, "--- PASS: TestTaggedOnly") {
		t.Errorf("tagged-only test did not run:\n%s", got)
	}
}

func TestNestedFailFast(t *testing.T) {
	got, err := run(t, "testdata/ffastsub", func(o *testrun.Options) {
		o.Verbose = true
		o.FailFast = true
	})
	if !errors.Is(err, testrun.ErrFailed) {
		t.Fatalf("Run err = %v, want ErrFailed", err)
	}
	if strings.Contains(got, "TestNested/second") || strings.Contains(got, "second must not run") {
		t.Errorf("later sibling subtest ran under -failfast:\n%s", got)
	}
}

func TestHostBoundTargetPackageLoadsSource(t *testing.T) {
	got, err := run(t, "../../pkg/importmanager", nil)
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, got)
	}
	if strings.Contains(got, "no index") || strings.Contains(got, "TRAP") || strings.Contains(got, "PANIC") {
		t.Errorf("host-bound target package was not source-loaded:\n%s", got)
	}
}

func TestBrokenNonTestFileIsNotTestOnly(t *testing.T) {
	got, err := run(t, "testdata/brokenmeta", nil)
	if !errors.Is(err, testrun.ErrFailed) {
		t.Fatalf("Run err = %v, want ErrFailed", err)
	}
	if !strings.Contains(got, "parsing //go:build line") {
		t.Errorf("broken non-test file was hidden by test-only synthesis:\n%s", got)
	}
	if strings.Contains(got, "=== RUN") {
		t.Errorf("test ran despite broken non-test file:\n%s", got)
	}
}

func TestEmptyPackage(t *testing.T) {
	const driver = "github.com/podhmo/minigo/internal/testrun/testdata/empty/driver"
	if got, err := run(t, "testdata/empty", nil); !errors.Is(err, testrun.ErrFailed) || !strings.Contains(got, "driver init") {
		t.Fatalf("the driver's init did not run without Empty: err = %v\n%s", err, got)
	}
	for _, isolate := range []bool{false, true} {
		got, err := run(t, "testdata/empty", func(o *testrun.Options) {
			o.Empty = []string{driver}
			o.Isolate = isolate
		})
		if err != nil {
			t.Errorf("isolate=%v: Run: %v\n%s", isolate, err, got)
		}
	}
}

// Cleanups run in the test's process: goroutines it started still answer.
func TestCleanupSharesProcess(t *testing.T) {
	got, err := run(t, "testdata/cleanupproc", func(o *testrun.Options) {
		o.Verbose = true
		o.TestTimeout = 2 * time.Second
	})
	if !errors.Is(err, testrun.ErrFailed) {
		t.Fatalf("Run err = %v, want ErrFailed", err)
	}
	for _, want := range []string{
		"worker stopped\n--- PASS: TestPass",
		"worker stopped\n--- FAIL: TestFatal",
		"worker stopped\n--- PANIC: TestPanic (0.00s)\n    panic: boom\n",
		"--- PANIC: TestGoroutinePanic (0.00s)\n    panic: in goroutine\n",
		"--- TRAP: TestExitZero (0.00s)\n    unexpected call to os.Exit(0) during test\n",
		"--- TRAP: TestTimeout (0.00s)\n    test timed out",
		"--- PASS: TestTempDirRemoved",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "not reached") {
		t.Errorf("a script cleanup ran in a dead process:\n%s", got)
	}
}

// TestSharedProcess: the tests of a package run in one process, so what one
// starts serves the next.
func TestSharedProcess(t *testing.T) {
	got, err := run(t, "testdata/sharedproc", nil)
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, got)
	}
}

// TestNewProcessAfterPanic: a test that ends the process does not stop the
// tests after it.
func TestNewProcessAfterPanic(t *testing.T) {
	got, err := run(t, "testdata/cleanupproc", func(o *testrun.Options) {
		o.Verbose = true
		o.Run = "TestGoroutinePanic|TestLast"
	})
	if !errors.Is(err, testrun.ErrFailed) {
		t.Fatalf("Run err = %v, want ErrFailed", err)
	}
	for _, want := range []string{
		"--- PANIC: TestGoroutinePanic (0.00s)\n    panic: in goroutine\n",
		"--- PASS: TestLast",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
}

// The package the runner binds itself cannot be emptied.
func TestEmptyRunnerPackage(t *testing.T) {
	_, err := run(t, "testdata/pass", func(o *testrun.Options) { o.Empty = []string{"testing"} })
	if err == nil || errors.Is(err, testrun.ErrFailed) || !strings.Contains(err.Error(), "--empty testing") {
		t.Errorf("Run = %v, want an operational error naming it", err)
	}
}

// Emptying the path an external test package has does not replace it.
func TestEmptyExternalPath(t *testing.T) {
	got, err := run(t, "testdata/external", func(o *testrun.Options) {
		o.Empty = []string{"github.com/podhmo/minigo/internal/testrun/testdata/external_test"}
	})
	if err != nil {
		t.Errorf("Run: %v\n%s", err, got)
	}
}

// A goroutine that ends the process after its test finished fails the run,
// and the next test still runs, in a new process.
func TestProcessEndsBetweenTests(t *testing.T) {
	const note = "minigo test: a goroutine that a finished test left running ended the process: "
	for _, tt := range []struct{ run, cause, pass string }{
		{"TestLeavePanic", "panic: late", "TestLeavePanic"},
		{"TestLeavePanic|TestNext", "panic: late", "TestNext"},
		{"TestLeaveExit", "unexpected call to os.Exit(0) during test", "TestLeaveExit"},
	} {
		out := &gateWriter{after: "--- PASS: TestLeave"}
		err := testrun.Run(t.Context(), testrun.Options{Dir: "testdata/endsbetween", Out: out, Verbose: true, Run: tt.run})
		if !errors.Is(err, testrun.ErrFailed) {
			t.Errorf("%s: Run err = %v, want ErrFailed", tt.run, err)
		}
		got := out.String()
		for _, want := range []string{note + tt.cause, "--- PASS: " + tt.pass} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: output missing %q:\n%s", tt.run, want, got)
			}
		}
	}
}

// gateWriter is a buffer that holds up the runner after it writes after,
// so that a goroutine of the finished test can end the process.
type gateWriter struct {
	strings.Builder
	after string
}

func (w *gateWriter) Write(p []byte) (int, error) {
	n, err := w.Builder.Write(p)
	if strings.Contains(string(p), w.after) {
		time.Sleep(100 * time.Millisecond)
	}
	return n, err
}

// The runner and goroutines of finished tests share Out; run with -race.
func TestOutputShared(t *testing.T) {
	got, err := run(t, "testdata/outputshared", func(o *testrun.Options) { o.Verbose = true })
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, got)
	}
	if n := strings.Count(got, "--- PASS: Test"); n != 3 {
		t.Errorf("%d PASS lines, want 3:\n%s", n, got)
	}
}
