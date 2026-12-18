package integrationtest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo"
	miniruntime "github.com/podhmo/minigo/runtime"
)

// runCaseTimeout bounds one regression run: a case that regresses into a
// HANG (e.g. a deadlock that stops firing) must fail the test, not stall
// the suite — a parked frame cannot be ctx-killed, so the run happens on
// a goroutine the test abandons on timeout.
const runCaseTimeout = 30 * time.Second

// TestDiffRegressions runs every case emitted by `tools/difffuzz gen -emit`
// (testdata/difffuzz/<slug>/{main.go,want.stdout}). want.stdout is the go
// toolchain's output, so a case needs no hand-written expectation.
//
// A want.err file pins an expected error outcome instead: a trap or fatal
// whose existence — not stdout — is the oracle (minigo's `runtime trap:`
// where gc compile-rejects, or `fatal error: ...` where both must die).
// The run must then fail with an error containing the file's trimmed
// contents; want.stdout still pins any output before the error.
//
// A case with a PENDING file is a known, unfixed divergence: it must still
// diverge. Once minigo matches go, the test fails asking to delete PENDING,
// so a fix is never left unpinned.
func TestDiffRegressions(t *testing.T) {
	dirs, err := filepath.Glob("../testdata/difffuzz/*/main.go")
	if err != nil {
		t.Fatal(err)
	}
	runDiffCases(t, dirs, "PENDING", nil)
}

// TestStrictLazyConformance is the M4-8b conformance job: the whole
// difffuzz corpus under WithStrictLazyCompile, against the same
// want.stdout/want.err/want.stderr oracles as TestDiffRegressions —
// output and TRAP equivalence with normal mode (and gc) in one check.
// A STRICT_PENDING file marks a case that only converges under normal
// mode: it must still diverge under strict, and matching asks to delete
// the marker, same protocol as PENDING.
func TestStrictLazyConformance(t *testing.T) {
	dirs, err := filepath.Glob("../testdata/difffuzz/*/main.go")
	if err != nil {
		t.Fatal(err)
	}
	runDiffCases(t, dirs, "STRICT_PENDING", []minigo.Option{minigo.WithStrictLazyCompile()})
}

// runDiffCases schedules one corpus set. Cases stay serial when they
// capture the process-wide stderr writer or mutate the host environment.
func runDiffCases(t *testing.T, dirs []string, pendingFile string, extra []minigo.Option) {
	for _, f := range dirs {
		dir := filepath.Dir(f)
		t.Run(filepath.Base(dir), func(t *testing.T) {
			if diffCaseParallelizable(dir) {
				t.Parallel()
			}
			runDiffCase(t, dir, pendingFile, extra)
		})
	}
}

func diffCaseParallelizable(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, "want.stderr")); err == nil {
		return false
	}
	b, err := os.ReadFile(filepath.Join(dir, "main.go"))
	return err != nil || !bytes.Contains(b, []byte("os.Setenv("))
}

// runDiffCase runs one difffuzz dir and applies the verdict contract:
// stdout against want.stdout, stderr against want.stderr when present,
// an error containing want.err's text when present, and the pending
// marker's must-still-diverge protocol. want.trapcode optionally pins the
// runtime.Trap code independently of the human-readable error text. A
// REQUIRES_NON_ROOT marker skips
// cases whose oracle depends on filesystem permission errors when running
// as root. extra prepends engine options (e.g. WithStrictLazyCompile).
func runDiffCase(t *testing.T, dir, pendingFile string, extra []minigo.Option) {
	if os.Geteuid() == 0 {
		if _, err := os.Stat(filepath.Join(dir, "REQUIRES_NON_ROOT")); err == nil {
			t.Skip("case requires a non-root user")
		}
	}
	{
		want, err := os.ReadFile(filepath.Join(dir, "want.stdout"))
		if err != nil {
			t.Fatal(err)
		}
		// want.err holds expected error text; want.trapcode implies
		// an error even when the text stays unpinned.
		wantErrText, err := os.ReadFile(filepath.Join(dir, "want.err"))
		hasWantErr := err == nil
		wantTrapCode, err := os.ReadFile(filepath.Join(dir, "want.trapcode"))
		expectTrapCode := err == nil
		expectErr := hasWantErr || expectTrapCode
		_, statErr := os.Stat(filepath.Join(dir, pendingFile))
		pending := statErr == nil
		// COMPILE_TIME_FACT (M0-7) labels cases whose expected
		// result leans on a compile-time fact — the file's text
		// names which. Together they are the M4-7/M4-8 acceptance set.
		if fact, err := os.ReadFile(filepath.Join(dir, "COMPILE_TIME_FACT")); err == nil {
			t.Log(strings.TrimSpace(string(fact)))
		}
		// A case with a want.stderr file also compares stderr (e.g.
		// builtin print/println output). Builtins write to os.Stderr
		// directly, so the run happens with os.Stderr redirected to
		// a pipe; subtests run serially, so the swap is safe.
		wantStderr, err := os.ReadFile(filepath.Join(dir, "want.stderr"))
		captureErr := err == nil

		type outcome struct {
			stdout string
			stderr string
			runErr error
		}
		resCh := make(chan outcome, 1)
		// The os.Stderr swap happens before the run goroutine starts
		// so it is never racy, and the pipe lives long enough for the
		// timeout path to close it: an abandoned run then writes to
		// the restored stderr and the reader drains and exits instead
		// of leaking on ReadAll.
		var stderrOld, pipeR, pipeW *os.File
		var done chan string
		if captureErr {
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatalf("os.Pipe: %v", err)
			}
			pipeR, pipeW = r, w
			stderrOld = os.Stderr
			os.Stderr = w
			done = make(chan string, 1)
			go func() {
				b, _ := io.ReadAll(r)
				done <- string(b)
			}()
		}
		go func() {
			var buf bytes.Buffer
			opts := append([]minigo.Option{testAssets}, extra...)
			opts = append(opts, minigo.WithOutput(&buf))
			// A SRC file lists packages to interpret from source (the
			// CLI's --src), one per line — for fixes on the source path
			// of a package that also has a host binding.
			if src, err := os.ReadFile(filepath.Join(dir, "SRC")); err == nil {
				modes := map[string]minigo.PackageMode{}
				for _, p := range strings.Fields(string(src)) {
					modes[p] = minigo.ModeSource
				}
				opts = append(opts, minigo.WithPackageModes(modes))
			}
			e := minigo.NewEngine("..", opts...)

			var runErr error
			var gotErr string
			_, runErr = e.Run(context.Background(), filepath.ToSlash(dir), "")
			if captureErr {
				pipeW.Close()
				gotErr = <-done
				os.Stderr = stderrOld
				pipeR.Close()
			}
			resCh <- outcome{stdout: buf.String(), stderr: gotErr, runErr: runErr}
		}()

		var res outcome
		select {
		case res = <-resCh:
		case <-time.After(runCaseTimeout):
			if stderrOld != nil {
				os.Stderr = stderrOld
				pipeW.Close()
				pipeR.Close()
			}
			t.Fatalf("run did not finish within %s (HANG regression?)", runCaseTimeout)
		}

		diff := cmp.Diff(string(want), res.stdout)
		if captureErr && diff == "" {
			diff = cmp.Diff(string(wantStderr), res.stderr)
		}
		errMatch := expectErr && res.runErr != nil &&
			(!hasWantErr || strings.Contains(res.runErr.Error(), strings.TrimSpace(string(wantErrText))))
		trapCodeMatch := true
		gotTrapCode := ""
		if expectTrapCode {
			trapCodeMatch = false
			var trap *miniruntime.Trap
			if errors.As(res.runErr, &trap) {
				gotTrapCode = string(trap.StableCode())
				trapCodeMatch = cmp.Diff(strings.TrimSpace(string(wantTrapCode)), gotTrapCode) == ""
			}
		}
		matched := diff == "" && (expectErr == (res.runErr != nil)) && (!expectErr || errMatch) && trapCodeMatch

		switch {
		case pending && matched:
			t.Errorf("%s now matches go: delete %s/%s to pin the fix", dir, dir, pendingFile)
		case pending:
			t.Skipf("known divergence (see %s/%s)", dir, pendingFile)
		case expectErr && res.runErr == nil && expectTrapCode:
			t.Errorf("expected trap code %q, but the run succeeded", strings.TrimSpace(string(wantTrapCode)))
		case expectErr && res.runErr == nil:
			t.Errorf("expected error containing %q, but the run succeeded", strings.TrimSpace(string(wantErrText)))
		case expectErr && !errMatch:
			t.Errorf("run error differs from %s/want.err (-want +got):\n%s", dir, cmp.Diff(strings.TrimSpace(string(wantErrText)), res.runErr.Error()))
		case expectTrapCode && !trapCodeMatch:
			t.Errorf("trap code differs from %s/want.trapcode (-want +got):\n%s", dir, cmp.Diff(strings.TrimSpace(string(wantTrapCode)), gotTrapCode))
		case diff != "":
			t.Errorf("output differs from go (-go +minigo):\n%s", diff)
			if !expectErr && res.runErr != nil {
				t.Errorf("run: %v", res.runErr)
			}
		case matched:
			// the pinned outcome holds — nothing to report
		case res.runErr != nil:
			t.Errorf("run: %v", res.runErr)
		}
	}
}
