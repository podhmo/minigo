package pkgvarcallback

import (
	"context"
	"fmt"
	"time"
)

type scriptCtx struct {
	done chan struct{}
	err  error
}

func (c *scriptCtx) Deadline() (time.Time, bool) { return time.Time{}, false }
func (c *scriptCtx) Done() <-chan struct{}       { return c.done }
func (c *scriptCtx) Err() error                  { return c.err }
func (c *scriptCtx) Value(any) any               { return nil }

var (
	parent = &scriptCtx{done: make(chan struct{})}
	child  context.Context

	limited = &scriptCtx{done: make(chan struct{})}
	valued  context.Context
	waited  <-chan struct{}
)

// Derive makes child from parent, and n more contexts that it cancels.
func Derive(n int) {
	child, _ = context.WithCancel(parent)
	for range n {
		_, cancel := context.WithCancel(parent)
		cancel()
	}
}

// Cancel cancels parent and waits for child.
func Cancel() string {
	parent.err = context.Canceled
	close(parent.done)
	<-child.Done()
	return child.Err().Error()
}

// Hold keeps a context that asks limited itself.
func Hold() {
	valued = context.WithValue(limited, "k", "v")
	waited = valued.Done()
}

// Expire reports what the kept context says before and after limited ends.
func Expire() string {
	open := valued.Err()
	limited.err = context.DeadlineExceeded
	close(limited.done)
	<-waited
	after, cancel := context.WithCancel(valued)
	defer cancel()
	return fmt.Sprint(open == nil, valued.Err() == context.DeadlineExceeded, valued.Done() == waited,
		after.Err() == context.DeadlineExceeded, valued.Value("k"))
}
