package integrationtest

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/podhmo/minigo"
)

// A goroutine that is still running when its program ends runs its deferred
// Unlock, also at a moment when it does not hold the lock. That must neither
// crash the host ("unlock of unlocked mutex") nor leave the lock held for the
// next call.
func TestExitWhileLocksAreGivenUp(t *testing.T) {
	const src = `package locks

import (
	"sync"
	"time"
)

var (
	mu   sync.Mutex
	rw   sync.RWMutex
	cond = sync.NewCond(&mu)
	n    int
)

func window() {
	mu.Lock()
	defer mu.Unlock()
	for {
		mu.Unlock()
		time.Sleep(time.Microsecond)
		mu.Lock()
	}
}

func Window() int {
	go window()
	time.Sleep(200 * time.Microsecond)
	mu.Lock()
	defer mu.Unlock()
	n++
	return n
}

func ReadWindow() int {
	go func() {
		rw.RLock()
		defer rw.RUnlock()
		for {
			rw.RUnlock()
			time.Sleep(time.Microsecond)
			rw.RLock()
		}
	}()
	time.Sleep(200 * time.Microsecond)
	rw.Lock()
	defer rw.Unlock()
	n++
	return n
}

func CondWait() int {
	go func() {
		mu.Lock()
		defer mu.Unlock()
		for {
			cond.Wait()
		}
	}()
	time.Sleep(200 * time.Microsecond)
	mu.Lock()
	defer mu.Unlock()
	cond.Broadcast()
	n++
	return n
}

// Contended leaves a goroutine waiting for the lock when it returns.
func Contended() int {
	mu.Lock()
	defer mu.Unlock()
	go func() {
		mu.Lock()
		defer mu.Unlock()
		n += 0
	}()
	time.Sleep(200 * time.Microsecond)
	n++
	return n
}

// Handoff locks here and unlocks in a goroutine that the end stops.
func Handoff() int {
	mu.Lock()
	n++
	r := n
	ready := make(chan bool)
	go func() {
		defer mu.Unlock()
		ready <- true
		select {}
	}()
	<-ready
	return r
}
`
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module locks\n\ngo 1.24\n", "locks.go": src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, fn := range []string{"Window", "ReadWindow", "CondWait", "Contended", "Handoff"} {
		t.Run(fn, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			e := minigo.NewEngine(dir)
			for i := range 200 {
				got, err := e.Run(ctx, "locks", fn)
				if err != nil {
					t.Fatalf("call %d: %v", i, err)
				}
				if got != int64(i+1) {
					t.Fatalf("call %d returned %v", i, got)
				}
			}
		})
	}
}
