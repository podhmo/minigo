package runtime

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
