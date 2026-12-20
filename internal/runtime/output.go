package runtime

import "io"

// TaskOutputWriter is the optional output-writer surface for execution attribution.
type TaskOutputWriter interface {
	io.Writer
	WriteTask(task *Task, p []byte) (int, error)
}

// CallerTask returns the caller's script task, tolerating a nil caller.
func CallerTask(v VMCaller) *Task {
	if v == nil {
		return nil
	}
	return v.Task()
}

// WriterForTask adapts task-aware output; non-task-aware facade targets stay unwrapped.
func WriterForTask(w io.Writer, task *Task) io.Writer {
	if w == nil {
		return nil
	}
	if target, ok := w.(interface {
		TaskOutputTarget() (TaskOutputWriter, bool)
	}); ok {
		if _, ok := target.TaskOutputTarget(); !ok {
			return w
		}
	} else if _, ok := w.(TaskOutputWriter); !ok {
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
