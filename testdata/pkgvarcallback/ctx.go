package pkgvarcallback

import (
	"context"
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
