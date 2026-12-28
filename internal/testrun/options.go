package testrun

import (
	"io"
	"time"

	"github.com/podhmo/minigo"
)

// Options is one `minigo test <dir>` or `minigo test <dir>/...` invocation.
type Options struct {
	Dir string // package directory, or dir/... for the packages below it; a filesystem path, not an import path
	Out io.Writer

	Verbose bool   // -v: stream === RUN / --- / log lines like go test -v
	Short   bool   // -short: bound to testing.Short()
	Run     string // -run: "/" separated unanchored regexps
	Count   int    // -count: run the whole suite this many times (<=0 runs it once)
	Timeout time.Duration
	// TestTimeout bounds each test invocation; it is not go test's suite-wide -timeout.
	TestTimeout time.Duration
	FailFast    bool // -failfast: stop scheduling after the first failing test
	Isolate     bool // fork an isolated engine session for each test
	FullTrace   bool // --full-trace: show interpreted stdlib frames

	// Modes/Tags carry `minigo run`'s --src/--deny/--tags plumbing:
	// Modes is minigo.WithPackageModes, Tags the build tag list.
	Modes  map[string]minigo.PackageMode
	Tags   []string
	GOROOT string

	// Empty (--empty) lists import paths bound as packages without members,
	// so importing one runs no code of it. It is for drivers a tested
	// package only blank-imports. Setup may bind the same path again.
	Empty []string

	// ChangedSince (--changed-since) is a git revision. Only the packages
	// affected by the changes since then run; see [selectChanged].
	ChangedSince string

	// CacheDir, when set, is where passes are kept: a package whose inputs
	// have not changed since it last passed is not run again. See
	// [passCache]. Setup's effect cannot be checked, so it turns this off.
	CacheDir string

	// Tagged (--tagged <tag>) adds the tag to the build config AND
	// restricts the run set to tests declared in files the tag selects
	// (x/storybook's "tag-gated test" semantics). Others are still
	// built — shared helpers compile — but reported as skipped in -v.
	Tagged string

	// assets, set for a dir/... run, shares parsed files among its packages.
	assets *minigo.AssetCache

	// ScriptProfiler, when non-nil, samples script stacks in every session
	// the run forks. The caller owns Stop and WriteTo.
	ScriptProfiler *minigo.ScriptProfiler

	// Setup, when non-nil, runs once on the base engine after the harness
	// installs its testing/flag bindings and before the target package
	// initializes. With Isolate, forked sessions inherit host bindings
	// and source replacements registered here; Setup does not run again
	// per test.
	Setup func(*minigo.Engine) error
}
