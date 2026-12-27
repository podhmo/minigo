package process

import (
	"runtime"
	"sync/atomic"
	"testing"
)

// TestNoDeadlockWhileWakeWaitsForCPU parks the only goroutine of a process
// while the goroutine with its wake stands in the scheduler's queue, on a
// host so busy that its turn comes later than deadlockQuiescence.
func TestNoDeadlockWhileWakeWaitsForCPU(t *testing.T) {
	var stop atomic.Bool
	defer stop.Store(true)
	for range 25 * runtime.GOMAXPROCS(0) {
		go func() {
			for !stop.Load() {
			}
		}()
	}
	p := New()
	const gid = 1
	p.EnterG(gid)
	defer p.LeaveG(gid)
	wake := make(chan struct{})
	go func() {
		runtime.Gosched() // to the end of the queue
		close(wake)
	}()
	p.Park(gid, Wake{})
	<-wake
	p.Unpark(gid)
	if err := p.FatalErr(); err != nil {
		t.Error(err)
	}
}
