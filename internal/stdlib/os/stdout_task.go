package stdos

import "github.com/podhmo/minigo/internal/runtime"

// WriteTask forwards execution attribution to the configured output when
// the embedder's writer supports it.
func (w *EngineStdout) WriteTask(task *runtime.Task, p []byte) (int, error) {
	return runtime.WriteTaskOutput(w.out(), task, p)
}

// TaskOutputTarget reports whether the configured output itself carries
// task attribution. Direct Write/WriteString interception must not bypass
// the ordinary writer methods when no task-aware target exists.
func (w *EngineStdout) TaskOutputTarget() (runtime.TaskOutputWriter, bool) {
	tw, ok := w.out().(runtime.TaskOutputWriter)
	return tw, ok
}
