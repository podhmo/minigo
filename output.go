package minigo

import "github.com/podhmo/minigo/internal/runtime"

// TaskOutputWriter is an optional interface for the writer passed to
// [WithOutput]. Output paths that know the calling script goroutine use
// WriteTask instead of Write; a nil task is the root script goroutine.
// Output reached through host code without caller context still uses Write.
//
// The writer must remain safe for concurrent use when script goroutines
// run in parallel.
type TaskOutputWriter = runtime.TaskOutputWriter
