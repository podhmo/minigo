//go:build unix

package process

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestStoppedHostIsNotADeadlock stops a host process for longer than
// deadlockQuiescence, again and again, while two of its goroutines hand a
// value back and forth. A stop that hits a hand-off leaves both marked as
// parked with a wake in flight, which is not a deadlock.
func TestStoppedHostIsNotADeadlock(t *testing.T) {
	if os.Getenv("MINIGO_PROCESS_HELPER") != "" {
		handOffUntilEOF()
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
	cmd.Env = append(os.Environ(), "MINIGO_PROCESS_HELPER=1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		time.Sleep(20 * time.Millisecond)
		_ = cmd.Process.Signal(syscall.SIGSTOP)
		time.Sleep(deadlockQuiescence + 50*time.Millisecond)
		_ = cmd.Process.Signal(syscall.SIGCONT)
	}
	stdin.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
}

// handOffUntilEOF runs the two goroutines until stdin closes, and exits
// with an error as soon as the process is declared deadlocked.
func handOffUntilEOF() {
	p := New()
	ping, pong := make(chan struct{}), make(chan struct{})
	op := func(gid int64, f func()) {
		p.Park(gid, Wake{})
		f()
		p.Unpark(gid)
	}
	p.EnterG(1)
	p.EnterG(2)
	go func() {
		for {
			op(1, func() { ping <- struct{}{} })
			op(1, func() { <-pong })
		}
	}()
	go func() {
		for {
			op(2, func() { <-ping })
			op(2, func() { pong <- struct{}{} })
		}
	}()
	go func() {
		<-p.Done()
		fmt.Println(p.FatalErr())
		os.Exit(1)
	}()
	_, _ = io.Copy(io.Discard, os.Stdin)
}

// TestDeadlockIsReported: with no wake in flight the fatal still comes.
func TestDeadlockIsReported(t *testing.T) {
	p := New()
	p.EnterG(1)
	p.Park(1, Wake{})
	select {
	case <-p.Done():
	case <-time.After(30 * time.Second):
		t.Fatal("no deadlock was reported")
	}
	if _, ok := p.FatalErr().(deadlockError); !ok {
		t.Errorf("got %v, want a deadlock", p.FatalErr())
	}
}

// TestStuckIsReleasedBeforeDeadlock: a goroutine that can do without its
// wait is woken first; the process fails only when nobody can go on.
func TestStuckIsReleasedBeforeDeadlock(t *testing.T) {
	p := New()
	p.EnterG(1)
	p.EnterG(2)
	stuck := make(chan struct{})
	p.Park(1, Wake{})
	p.Park(2, Wake{Stuck: stuck})
	select {
	case <-stuck:
	case <-p.Done():
		t.Fatal("reported a deadlock instead of releasing the goroutine")
	case <-time.After(30 * time.Second):
		t.Fatal("the goroutine was not released")
	}
	p.Unpark(2)
	p.Park(2, Wake{})
	select {
	case <-p.Done():
	case <-time.After(30 * time.Second):
		t.Fatal("no deadlock was reported")
	}
}
