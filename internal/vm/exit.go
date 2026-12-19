package vm

import "github.com/podhmo/minigo/internal/runtime"

// procExit is the unwind raised in a parked goroutine when its process
// ends (root Call returned, or a sibling goroutine's panic failed the
// process). It is deliberately not a *runtime.Panic: defers still run
// but recover() cannot see it, and it is swallowed at the spawn
// boundary — the Go analogue is process exit, where other goroutines
// die without a catchable panic.
type procExit struct{}

func (procExit) Error() string { return "minigo: process exited" }

// ExitRequest is the process-exit error type used by os.Exit(code).
type ExitRequest = runtime.ExitRequest

// IsProcExit reports whether err is the error a goroutine gets when its
// process ends under it (the root Call returned, or a sibling goroutine
// failed the process). Host code collecting [runtime.Task] errors can skip
// these to find the real failure.
func IsProcExit(err error) bool { _, ok := err.(procExit); return ok }
