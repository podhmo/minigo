package dep

import "time"

const Max = 10 + ('z' - 'a' + 1)

type T struct{}

func (T) Over(n int) bool { return n > Max }
func (T) Ready() bool     { return ready }

func Over(n int) bool { return T{}.Over(n) }

var ready bool

// Joined comes from a goroutine that uses this package while the
// initializer waits for it.
var Joined = viaGoroutine()

func viaGoroutine() bool {
	time.Sleep(50 * time.Millisecond)
	ch := make(chan bool)
	go func() { ch <- T{}.Over(50) && Over(50) }()
	return <-ch
}

func init() { ready = true }
