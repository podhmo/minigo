package vm

import (
	"go/token"
	"os"

	"github.com/podhmo/minigo/internal/runtime"
)

// initialTracebackMode captures the display setting when a process VM's
// first Call starts. After that the mode rides on the VM and on each error,
// so script os.Setenv/Unsetenv calls cannot change their own traceback.
func initialTracebackMode(h Hooks) runtime.TracebackMode {
	if h.TracebackMode != nil {
		if mode := h.TracebackMode(); mode != "" {
			return mode
		}
	}
	if os.Getenv("MINIGO_TRACEBACK") == "all" {
		return runtime.TracebackFull
	}
	return runtime.TracebackFolded
}

func stampTracebackMode(r any, mode runtime.TracebackMode) {
	switch e := r.(type) {
	case *runtime.Trap:
		if e.TracebackMode == "" {
			e.TracebackMode = mode
		}
	case *runtime.Panic:
		if e.TracebackMode == "" {
			e.TracebackMode = mode
		}
	}
}

// addTraceFrame appends one frame to a trap or panic while keeping its
// optional metadata aligned with the rendered frame list.
func addTraceFrame(r any, entry string, info runtime.TracebackFrame, mode runtime.TracebackMode) {
	stampTracebackMode(r, mode)
	switch e := r.(type) {
	case *runtime.Trap:
		e.AddTracebackFrame(entry, info)
	case *runtime.Panic:
		e.AddTracebackFrame(entry, info)
	}
}

// appendTraceFrames copies frames underneath r, preserving whatever
// metadata the original trace collected. Manually built traces may have a
// short or empty FrameInfo slice; missing entries mean "not stdlib".
func appendTraceFrames(r any, frames []string, infos []runtime.TracebackFrame, mode runtime.TracebackMode) {
	for i, entry := range frames {
		var info runtime.TracebackFrame
		if i < len(infos) {
			info = infos[i]
		}
		addTraceFrame(r, entry, info, mode)
	}
}

// traceFrameInfo classifies a script frame — or the call site a builtin
// error is attributed to — for traceback folding. A host builtin called
// directly from user code therefore stays visible, while interpreted
// stdlib internals fold.
func traceFrameInfo(f *frame) runtime.TracebackFrame {
	if f == nil || f.fn == nil || f.fn.Pkg == nil {
		return runtime.TracebackFrame{}
	}
	return runtime.TracebackFrame{
		PackagePath: f.fn.Pkg.Path,
		Standard:    f.fn.Pkg.Standard,
	}
}

// syntheticTraceFrame renders one synthetic entry as the one-element
// frame/metadata pair appendTraceFrames consumes.
func syntheticTraceFrame(v *VM, f *frame, pos token.Pos, name string) ([]string, []runtime.TracebackFrame) {
	return []string{v.frameLine(f, pos, name, true)}, []runtime.TracebackFrame{traceFrameInfo(f)}
}
