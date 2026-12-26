package testrun

import (
	"io"
	"sync"

	"github.com/podhmo/minigo/internal/runtime"
)

// lockOutput returns a writer that serializes writes to w: the runner
// reports on one test while goroutines an earlier one left running print.
func lockOutput(w io.Writer) io.Writer {
	lw := &lockedWriter{w: w}
	if tw, ok := w.(runtime.TaskOutputWriter); ok {
		return &lockedTaskWriter{lockedWriter: lw, tw: tw}
	}
	return lw
}

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// lockedTaskWriter is a lockedWriter for a task-aware destination.
type lockedTaskWriter struct {
	*lockedWriter
	tw runtime.TaskOutputWriter
}

func (l *lockedTaskWriter) WriteTask(task *runtime.Task, p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.tw.WriteTask(task, p)
}
