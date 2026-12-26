package endsbetween

import (
	"os"
	"testing"
	"time"
)

func TestLeavePanic(t *testing.T) {
	go func() {
		time.Sleep(30 * time.Millisecond)
		panic("late")
	}()
}

func TestLeaveExit(t *testing.T) {
	go func() {
		time.Sleep(30 * time.Millisecond)
		os.Exit(0)
	}()
}

func TestNext(t *testing.T) {}
