package cleanupproc

import (
	"os"
	"testing"
	"time"
)

var tempDir string

// startWorker returns a goroutine's stop function, which waits for it the
// way httptest.Server.Close waits for its connections.
func startWorker(t *testing.T) {
	stop, done := make(chan bool), make(chan bool)
	go func() {
		<-stop
		close(done)
	}()
	t.Cleanup(func() {
		close(stop)
		<-done
		t.Log("worker stopped")
	})
}

func TestPass(t *testing.T) { startWorker(t) }

func TestFatal(t *testing.T) {
	startWorker(t)
	t.Fatal("fatal")
}

func TestPanic(t *testing.T) {
	startWorker(t)
	panic("boom")
}

func TestGoroutinePanic(t *testing.T) {
	t.Cleanup(func() { t.Log("not reached") })
	go func() { panic("in goroutine") }()
	time.Sleep(time.Hour)
}

func TestExitZero(t *testing.T) {
	t.Cleanup(func() { t.Log("not reached") })
	os.Exit(0)
}

func TestTimeout(t *testing.T) {
	tempDir = t.TempDir()
	t.Cleanup(func() { t.Log("not reached") })
	time.Sleep(time.Hour)
}

func TestTempDirRemoved(t *testing.T) {
	if _, err := os.Stat(tempDir); tempDir == "" || !os.IsNotExist(err) {
		t.Errorf("Stat(%q) = %v", tempDir, err)
	}
}

// TestLast runs after tests that ended their process.
func TestLast(t *testing.T) {}
