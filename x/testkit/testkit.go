// Package testkit runs minigo test suites from embedding Go programs.
//
// [Run] is the host-side form of the minigo test command: it builds a
// directory's internal *_test.go files, discovers TestXxx functions,
// executes them with minigo, and writes the go-test-shaped report.
// [Options.Setup] lets the embedding application install host bindings or
// source replacements before the target package initializes, so the same
// discovery, isolation, reporting, timeout, and tagged-file logic applies
// to application-specific engines.
package testkit

import (
	"context"

	"github.com/podhmo/minigo/internal/testrun"
)

// ErrFailed is Run's result when the suite ran but did not pass.
// Operational failures and Setup errors are distinct returned errors.
var ErrFailed = testrun.ErrFailed

// Run executes one minigo test suite. It returns nil when every selected
// test passes, [ErrFailed] when the suite ran but had a failure outcome,
// and another error when the runner or [Options.Setup] cannot operate.
func Run(ctx context.Context, o Options) error {
	return testrun.Run(ctx, o.internal())
}
