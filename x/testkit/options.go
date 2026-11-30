package testkit

import (
	"io"
	"time"

	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/internal/testrun"
)

// Options is one [Run] invocation.
type Options struct {
	Dir string    // package filesystem directory; empty means the current directory
	Out io.Writer // report destination; nil discards output

	Verbose bool          // stream === RUN / --- / log lines like go test -v
	Short   bool          // bound to testing.Short()
	Run     string        // "/" separated unanchored regexps, like go test -run
	Count   int           // run the whole suite this many times (<=0 runs it once)
	Timeout time.Duration // suite-wide deadline, like go test -timeout
	// TestTimeout bounds each top-level test invocation independently of Timeout.
	TestTimeout time.Duration
	FailFast    bool // stop scheduling after the first failing test
	Isolate     bool // fork an isolated engine session for each test

	// Modes is minigo.WithPackageModes; Tags is the build tag list.
	Modes  map[string]minigo.PackageMode
	Tags   []string
	GOROOT string

	// Tagged adds the tag to the build config and restricts the run set to
	// tests declared in files the tag selects. Other tests are still built —
	// shared helpers compile — but reported as skipped when Verbose is true.
	Tagged string

	// Setup runs once on the base engine after the runner installs its
	// testing and flag bindings and before the target package initializes.
	// It can register host packages with [minigo.Engine.Bind] or replace
	// source functions with [minigo.Engine.ReplaceSourceFunc]; the replacement
	// registration may load the target package, but [minigo.Engine.Package]
	// does not initialize it. When Isolate is true, each test's forked session
	// inherits those bindings and replacements; Setup does not run again per
	// session. A non-nil error stops the run and is returned as an operational
	// error, not as [ErrFailed].
	Setup func(*minigo.Engine) error
}

func (o Options) internal() testrun.Options {
	return testrun.Options{
		Dir:         o.Dir,
		Out:         o.Out,
		Verbose:     o.Verbose,
		Short:       o.Short,
		Run:         o.Run,
		Count:       o.Count,
		Timeout:     o.Timeout,
		TestTimeout: o.TestTimeout,
		FailFast:    o.FailFast,
		Isolate:     o.Isolate,
		Modes:       o.Modes,
		Tags:        o.Tags,
		GOROOT:      o.GOROOT,
		Tagged:      o.Tagged,
		Setup:       o.Setup,
	}
}
