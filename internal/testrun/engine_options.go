package testrun

import (
	"io"
	"os"

	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/resolve"
	"github.com/podhmo/minigo/internal/runtime"
)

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
