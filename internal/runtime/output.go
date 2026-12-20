package runtime

import "io"

// TaskOutputWriter is the optional output-writer surface for embedders
// that need execution attribution. Output paths that know the calling
// script goroutine use WriteTask instead of Write; a nil task is the
// root script goroutine. Output reached through host code without caller
// context still uses Write.
type TaskOutputWriter interface {
	io.Writer
	WriteTask(task *Task, p []byte) (int, error)
}

// CallerTask returns the caller's script task, tolerating a nil caller in
// direct host invocations of intrinsics.
func CallerTask(v VMCaller) *Task {
	if v == nil {
		return nil
	}
	return v.Task()
}

// WriterForTask adapts w so writes carry task when w implements
// TaskOutputWriter. It returns w unchanged otherwise.
func WriterForTask(w io.Writer, task *Task) io.Writer {
	if w == nil {
		return nil
	}
	if _, ok := w.(TaskOutputWriter); !ok {
		return w
	}
	return taskOutputWriter{w: w, task: task}
}

// WriteTaskOutput writes p through w's task-aware surface when available.
func WriteTaskOutput(w io.Writer, task *Task, p []byte) (int, error) {
	if tw, ok := w.(TaskOutputWriter); ok {
		return tw.WriteTask(task, p)
	}
	return w.Write(p)
}

type taskOutputWriter struct {
	w    io.Writer
	task *Task
}

func (w taskOutputWriter) Write(p []byte) (int, error) {
	return WriteTaskOutput(w.w, w.task, p)
}
