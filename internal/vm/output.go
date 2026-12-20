package vm

import (
	"io"

	"github.com/podhmo/minigo/internal/runtime"
)

// taskOutputMethod rewrites the write-like methods of a task-aware output
// facade so a direct script method call carries the calling script task.
// The replacement has the same receiverless signature as the host method,
// so the ordinary reflect-call marshalling path still converts arguments
// and results.
func taskOutputMethod(hv any, name string, vc runtime.VMCaller) (any, bool) {
	tw, ok := hv.(runtime.TaskOutputWriter)
	if target, hasTarget := hv.(interface {
		TaskOutputTarget() (runtime.TaskOutputWriter, bool)
	}); hasTarget {
		tw, ok = target.TaskOutputTarget()
	}
	if !ok {
		return nil, false
	}
	task := runtime.CallerTask(vc)
	switch name {
	case "Write":
		return func(p []byte) (int, error) {
			return tw.WriteTask(task, p)
		}, true
	case "WriteString":
		return func(s string) (int, error) {
			return tw.WriteTask(task, []byte(s))
		}, true
	case "ReadFrom":
		return func(r io.Reader) (int64, error) {
			return io.Copy(runtime.WriterForTask(tw, task), r)
		}, true
	}
	return nil, false
}
