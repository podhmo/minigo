package minigo

import (
	"path/filepath"

	"github.com/podhmo/minigo/internal/runtime"
)

// WithTracebackMode sets how tracebacks render interpreted standard-library
// frames. The empty mode defers to MINIGO_TRACEBACK when each Call starts;
// an explicit mode is fixed for the run, so a script mutating the host
// environment cannot change its own traceback.
func WithTracebackMode(mode runtime.TracebackMode) Option {
	return func(e *Engine) { e.tracebackMode = mode }
}

// WithFullTrace renders every collected traceback frame, including
// interpreted standard-library internals folded by default.
// MINIGO_TRACEBACK=all enables the same mode when a Call starts.
func WithFullTrace() Option {
	return WithTracebackMode(runtime.TracebackFull)
}

// WithTracebackDir sets the base directory for relative traceback paths.
// This is display-only: script file operations still follow the virtual
// working directory, and os.Chdir inside a script does not move this base.
// The default is the engine's initial virtual working directory.
func WithTracebackDir(dir string) Option {
	return func(e *Engine) {
		if abs, err := filepath.Abs(dir); err == nil {
			e.tracebackDir = abs
		}
	}
}

func (e *Engine) tracebackAbs(p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(e.tracebackDir, p)
}

func (e *Engine) traceMode() runtime.TracebackMode { return e.tracebackMode }
