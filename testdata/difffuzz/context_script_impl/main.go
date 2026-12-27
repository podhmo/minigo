package main

import (
	"context"
	"fmt"
	"time"
)

type my struct {
	context.Context
	name string
}

func (m *my) Value(k any) any {
	if k == "n" {
		return m.name
	}
	return m.Context.Value(k)
}

type bare struct {
	ch  chan struct{}
	err error
}

func (b *bare) Deadline() (time.Time, bool) { return time.Time{}, false }
func (b *bare) Done() <-chan struct{}       { return b.ch }
func (b *bare) Err() error                  { return b.err }
func (b *bare) Value(k any) any             { return fmt.Sprint("bare:", k) }

type nilctx struct{ m map[string]int }

func (b *nilctx) Deadline() (d time.Time, ok bool) { return }
func (b *nilctx) Done() <-chan struct{}            { return nil }
func (b *nilctx) Err() error                       { return nil }
func (b *nilctx) Value(k any) any {
	if k == 0 {
		return b
	}
	return nil
}

func main() {
	m := &my{context.Background(), "x"}
	c, cancel := context.WithCancel(m)
	fmt.Println(c.Value("n"), c.Err())
	cancel()
	<-c.Done()
	fmt.Println(c.Err(), m.Err())
	b := &bare{ch: make(chan struct{})}
	c2, cancel2 := context.WithTimeout(b, time.Hour)
	defer cancel2()
	fmt.Println(c2.Value(3), c2.Err())
	b.err = context.Canceled
	close(b.ch)
	<-c2.Done()
	fmt.Println(c2.Err())
	n := &nilctx{}
	c3, cancel3 := context.WithCancelCause(n)
	fmt.Println(c3.Value(0) == any(n), c3.Err())
	cancel3(fmt.Errorf("why"))
	fmt.Println(context.Cause(c3))
	c4 := context.WithValue(n, "a", 1)
	fmt.Println(c4.Value("a"), c4.Value("b"))
	fmt.Println(context.WithoutCancel(n).Value("z"))
	fmt.Println(<-c3.Done())
	ctx, can := context.WithCancel(context.Background())
	can()
	x, ok := <-ctx.Done()
	fmt.Println(x, ok, any(<-ctx.Done()) != nil)
}
