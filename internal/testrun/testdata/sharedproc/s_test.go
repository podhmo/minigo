// Package sharedproc has a worker goroutine that the first test starts and
// every test uses: the tests of a package run in one process.
package sharedproc

import (
	"sync"
	"testing"
)

var (
	start    sync.Once
	requests = make(chan chan int)
)

func ask() int {
	start.Do(func() {
		go func() {
			n := 0
			for reply := range requests {
				n++
				reply <- n
			}
		}()
	})
	reply := make(chan int)
	requests <- reply
	return <-reply
}

func TestFirst(t *testing.T) {
	if got := ask(); got != 1 {
		t.Errorf("ask() = %d, want 1", got)
	}
}

func TestSecond(t *testing.T) {
	if got := ask(); got != 2 {
		t.Errorf("ask() = %d, want 2", got)
	}
}
