package builtin

import (
	"fmt"
	"io"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/source"
)

// hostEnv is the engine surface builtins may observe: the //go:embed
// path/type surface plus the configured output writer.
type hostEnv interface {
	source.EmbedEnv
	Out() io.Writer
}

func engineOutput(ee hostEnv) func() io.Writer {
	return func() io.Writer {
		if ee != nil {
			if w := ee.Out(); w != nil {
				return w
			}
		}
		return io.Discard
	}
}

// printBuiltin matches gc's operand concatenation: print(1, 2) writes
// "12" with no separator at all.
func printBuiltin(out func() io.Writer) func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
	return func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		w := runtime.WriterForTask(out(), runtime.CallerTask(v))
		for _, a := range args {
			fmt.Fprint(w, hostbridge.Display(materializerOf(v), a))
		}
		return runtime.NIL, nil
	}
}

// printlnBuiltin matches gc's operand spacing: println always spaces its
// operands and terminates the line.
func printlnBuiltin(out func() io.Writer) func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
	return func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		parts := make([]any, len(args))
		for i, a := range args {
			parts[i] = hostbridge.Display(materializerOf(v), a)
		}
		fmt.Fprintln(runtime.WriterForTask(out(), runtime.CallerTask(v)), parts...)
		return runtime.NIL, nil
	}
}
