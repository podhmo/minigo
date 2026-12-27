package execution

import (
	"fmt"
	"sync"
)

// Init runs a package's initializer at most once and caches its
// failure. It is type-free so runtime can own the state marking around
// it: the package decides what "failed" means through the fail
// callback, while Init keeps the once semantics — including the panic
// case, where the run is consumed whether or not an error is recorded.
type Init struct {
	mu   sync.Mutex
	done chan struct{} // nil before the run, closed after it
	err  error
}

// begin claims the single run for the caller, or reports false when there
// is one already. done is closed when that run ends.
func (i *Init) begin() (done chan struct{}, first bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.done != nil {
		return i.done, false
	}
	i.done = make(chan struct{})
	return i.done, true
}

// Run executes fn when it has not run before, and returns the cached
// error of the single run. fail (may be nil) observes every recorded
// error — a returned error and a panic alike — so the caller can mark
// its own failed state. A panic inside fn is converted to the cached
// error and then re-panicked: the run is consumed either way,
// and recording first keeps later callers from seeing a
// successful-but-partial initialization.
func (i *Init) Run(fn func() error, fail func(error)) error {
	return i.RunWait(fn, fail, func(done <-chan struct{}) bool {
		<-done
		return true
	})
}

// RunWait is Run whose caller decides how to wait for a run in progress on
// another goroutine: wait returns true once done is closed, or false to
// give up. RunWait then returns nil although the run has not ended.
func (i *Init) RunWait(fn func() error, fail func(error), wait func(done <-chan struct{}) bool) error {
	done, first := i.begin()
	if !first {
		select {
		case <-done:
		default:
			if !wait(done) {
				return nil
			}
		}
		return i.err
	}
	defer close(done)
	defer func() {
		if v := recover(); v != nil {
			i.err = asError(v)
			if fail != nil {
				fail(i.err)
			}
			panic(v)
		}
	}()
	if err := fn(); err != nil {
		i.err = err
		if fail != nil {
			fail(err)
		}
	}
	return i.err
}

// Try is Run without failure marking or re-panicking: a panic inside fn
// is converted to the cached error and swallowed, so callers can fall
// back to a fuller initialization afterwards.
func (i *Init) Try(fn func() error) (err error) {
	done, first := i.begin()
	if !first {
		<-done
		return i.err
	}
	defer close(done)
	defer func() {
		if v := recover(); v != nil {
			i.err = asError(v)
			err = i.err
		}
	}()
	i.err = fn()
	return i.err
}

func asError(v any) error {
	if e, ok := v.(error); ok {
		return e
	}
	return fmt.Errorf("panic: %v", v)
}
