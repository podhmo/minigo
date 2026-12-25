package runtime

import (
	"sync"
	"sync/atomic"
)

// CellLazyState is the pending type and zero-value resolution of a
// preinitialized package variable. Its mutex orders the first preparation
// against writes through the early cell; PrepareHook and the declaration
// data it captures are released when preparation finishes or is cancelled.
type CellLazyState struct {
	PrepareHook      func(*Cell)
	CurrentGoroutine func() int64

	mu        sync.Mutex
	written   bool
	owner     int64
	preparing bool
	done      chan struct{}
	ready     atomic.Bool
}

// Pending reports whether lazy resolution has not completed or been cancelled.
func (s *CellLazyState) Pending() bool { return s != nil && !s.ready.Load() }

// Written reports whether a value reached the cell before resolution.
func (s *CellLazyState) Written() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.written
}

// Publish stores the resolved type and zero value unless an earlier write
// already supplied the value. The same mutex orders this choice against
// MarkStore, so the zero never overwrites or overlaps an early store.
func (s *CellLazyState) Publish(c *Cell, typ *TypeDef, zero Value) {
	s.mu.Lock()
	c.Typ = typ
	if !s.written && zero != nil {
		c.Elem = zero
	}
	s.written = true
	s.mu.Unlock()
}

// Prepare resolves a lazy cell value once. A foreign goroutine waits for
// an in-progress preparation; a reentrant call on the owner goroutine
// returns rather than deadlocking on the cyclic read.
func (c *Cell) Prepare() {
	if state := c.Lazy; state != nil && state.Pending() {
		state.prepare(c)
	}
}

// CancelLazy discards pending lazy resolution without computing the zero
// value, waiting for a preparation already in progress. An explicit variable
// initializer uses it before overwriting the cell with its own value.
func (c *Cell) CancelLazy() {
	if state := c.Lazy; state != nil && state.Pending() {
		state.discard()
	}
}

// MarkStore records a write that reached a lazy cell before resolution.
// Callers invoke it before mutating Elem so Publish cannot race the store.
func (c *Cell) MarkStore() {
	if state := c.Lazy; state != nil && state.Pending() {
		state.markStore()
	}
}

// Value is the cell's stored value after lazy preparation.
func (c *Cell) Value() Value {
	c.Prepare()
	return c.Elem
}

// DeclaredTyp is the cell's declared type after lazy preparation.
func (c *Cell) DeclaredTyp() *TypeDef {
	c.Prepare()
	return c.Typ
}

// prepare claims the first lazy resolution. The hook runs outside the
// state mutex so a large zero value does not block writes whose only lazy
// state update is MarkStore; Publish serializes the final assignment with
// those writes. Foreign callers wait on done, while the owner re-entering
// through a cyclic type/value walk returns with the not-yet-published cell.
func (s *CellLazyState) prepare(c *Cell) {
	s.mu.Lock()
	if !s.Pending() {
		s.mu.Unlock()
		return
	}
	if s.preparing {
		if s.owner != 0 && s.owner == s.goroutine() {
			s.mu.Unlock()
			return
		}
		done := s.done
		s.mu.Unlock()
		<-done
		return
	}
	s.preparing = true
	s.owner = s.goroutine()
	s.done = make(chan struct{})
	hook := s.PrepareHook
	s.mu.Unlock()

	defer s.finish()
	if hook != nil {
		hook(c)
	}
}

// finish publishes the prepared state even when the hook panics: waiting
// goroutines must not stay blocked behind a failed initialization step.
func (s *CellLazyState) finish() {
	s.mu.Lock()
	s.PrepareHook = nil
	s.owner = 0
	s.preparing = false
	s.ready.Store(true)
	close(s.done)
	s.mu.Unlock()
}

// discard cancels resolution before it starts. Once preparation is already
// running its writes can be ordered only by letting it finish, so the
// caller waits for the same completion channel as a reader.
func (s *CellLazyState) discard() {
	s.mu.Lock()
	if s.preparing {
		done := s.done
		s.mu.Unlock()
		<-done
		return
	}
	if s.Pending() {
		s.PrepareHook = nil
		s.ready.Store(true)
	}
	s.mu.Unlock()
}

func (s *CellLazyState) markStore() {
	s.mu.Lock()
	if s.Pending() {
		s.written = true
	}
	s.mu.Unlock()
}

func (s *CellLazyState) goroutine() int64 {
	if s.CurrentGoroutine == nil {
		return 0
	}
	return s.CurrentGoroutine()
}
