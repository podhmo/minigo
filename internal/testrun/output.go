package testrun

import (
	"io"
	"sync"

	"github.com/podhmo/minigo/internal/runtime"
)

// lockOutput returns a writer that serializes writes to w: the runner
// reports on one test while goroutines an earlier one left running print.
// Such a goroutine can outlive its process by one write, so release makes
// later writes no-ops and w is the caller's again.
func lockOutput(w io.Writer) (locked io.Writer, release func()) {
	lw := &lockedWriter{w: w}
	release = func() {
		lw.mu.Lock()
		defer lw.mu.Unlock()
		lw.released = true
	}
	if tw, ok := w.(runtime.TaskOutputWriter); ok {
		return &lockedTaskWriter{lockedWriter: lw, tw: tw}, release
	}
	return lw, release
}

type lockedWriter struct {
	mu       sync.Mutex
	w        io.Writer
	released bool
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	return l.write(p, l.w.Write)
}

func (l *lockedWriter) write(p []byte, write func([]byte) (int, error)) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.released {
		return len(p), nil
	}
	return write(p)
}

// lockedTaskWriter is a lockedWriter for a task-aware destination.
type lockedTaskWriter struct {
	*lockedWriter
	tw runtime.TaskOutputWriter
}

func (l *lockedTaskWriter) WriteTask(task *runtime.Task, p []byte) (int, error) {
	return l.write(p, func(p []byte) (int, error) { return l.tw.WriteTask(task, p) })
}
