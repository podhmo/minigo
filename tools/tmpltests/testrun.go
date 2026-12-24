package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/internal/testrun"
)

// checkedWriter keeps the first write failure from report emission: a
// full or disappearing report file must fail the harness instead of
// leaving a truncated report behind a successful exit.
type checkedWriter struct {
	w   io.Writer
	mu  sync.Mutex
	err error
}

func (w *checkedWriter) Write(p []byte) (int, error) {
	n, err := w.w.Write(p)
	if err != nil {
		w.mu.Lock()
		if w.err == nil {
			w.err = err
		}
		w.mu.Unlock()
	}
	return n, err
}

func (w *checkedWriter) Err() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.err
}

// renameSrcTests turns copied upstream *_srctest.go files into internal
// test files for the testrun runner.
func renameSrcTests(pkgDir string) error {
	ents, err := os.ReadDir(pkgDir)
	if err != nil {
		return err
	}
	for _, e := range ents {
		name := e.Name()
		if !strings.HasSuffix(name, "_srctest.go") {
			continue
		}
		to := strings.TrimSuffix(name, "_srctest.go") + "_test.go"
		if err := os.Rename(filepath.Join(pkgDir, name), filepath.Join(pkgDir, to)); err != nil {
			return err
		}
	}
	return nil
}

// runTestRun executes the copied internal test files in one minigo-test
// invocation. The scratch GOROOT is passed as resolver state rather than
// through the process environment, and each test gets an isolated engine
// session so package-level mutation cannot change a later test's oracle.
func runTestRun(pkgDir, gr, srcList, only string, timeout time.Duration, report string) error {
	if err := renameSrcTests(pkgDir); err != nil {
		return err
	}
	modes := map[string]minigo.PackageMode{}
	for _, path := range strings.Split(srcList, ",") {
		if path != "" {
			modes[path] = minigo.ModeSource
		}
	}
	out, reportFile, err := testRunOutput(report)
	if err != nil {
		return err
	}
	err = testrun.Run(context.Background(), testrun.Options{
		Dir:         pkgDir,
		Out:         out,
		Verbose:     true,
		Run:         only,
		TestTimeout: timeout,
		Isolate:     true,
		Modes:       modes,
		GOROOT:      gr,
	})
	err = finishTestRunOutput(reportFile, out, err)
	if err == testrun.ErrFailed {
		// tmpltests is a conformance report harness: like the process
		// runner, non-passing upstream tests are data in the report rather
		// than a failure of the harness itself.
		return nil
	}
	return err
}

// testRunOutput mirrors verbose output to stdout and, when report is set,
// to the report file the process runner would have written.
func testRunOutput(report string) (*checkedWriter, *os.File, error) {
	out := io.Writer(os.Stdout)
	if report == "" {
		return &checkedWriter{w: out}, nil, nil
	}
	f, err := os.Create(report)
	if err != nil {
		return nil, nil, err
	}
	return &checkedWriter{w: io.MultiWriter(os.Stdout, f)}, f, nil
}

// finishTestRunOutput closes the report; write/close failures are harness errors.
func finishTestRunOutput(reportFile *os.File, out *checkedWriter, err error) error {
	var writeErr error
	if reportFile != nil {
		writeErr = reportFile.Close()
	}
	if werr := out.Err(); writeErr == nil {
		writeErr = werr
	}
	if writeErr != nil {
		err = writeErr
	}
	return err
}
