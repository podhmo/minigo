package mtesting

import (
	"fmt"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestRunCleanupsDrainsLateRegistrationAndPanic(t *testing.T) {
	tr := NewT(&Suite{}, "TestX", "x_test.go:1")
	var order []string
	tr.AddCleanup(func() {
		order = append(order, "first-registered")
		panic("boom")
	})
	tr.AddCleanup(func() {
		order = append(order, "last-registered")
		tr.AddCleanup(func() { order = append(order, "late") })
	})

	err := runCleanups(nil, tr)
	if err == nil {
		t.Fatal("runCleanups returned nil after a panicking cleanup")
	}
	if diff := cmp.Diff([]string{"last-registered", "late", "first-registered"}, order); diff != "" {
		t.Errorf("cleanup order mismatch (-want +got):\n%s", diff)
	}
	if got := tr.CleanupCount(); got != 0 {
		t.Errorf("cleanupCount = %d, want 0", got)
	}
}

func TestCleanupRegistrationConcurrent(t *testing.T) {
	tr := NewT(&Suite{}, "TestX", "x_test.go:1")
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				tr.AddCleanup(func() {})
			}
		}()
	}
	wg.Wait()
	if got := tr.CleanupCount(); got != 800 {
		t.Errorf("cleanupCount = %d, want 800", got)
	}
}

func TestContextCanceledBeforeCleanup(t *testing.T) {
	tr := NewT(&Suite{}, "TestX", "x_test.go:1")
	canceled := false
	tr.AddCleanup(func() {
		select {
		case <-tr.Context().Done():
			canceled = true
		default:
		}
	})
	tr.cancelContext()
	if err := runCleanups(nil, tr); err != nil {
		t.Fatalf("runCleanups: %v", err)
	}
	if !canceled {
		t.Error("test context was not canceled before cleanup")
	}
}

func TestStopOfUnwrapsSentinel(t *testing.T) {
	tr := NewT(&Suite{}, "TestX", "x_test.go:1")
	err := fmt.Errorf("outer: %w", &stopError{t: tr})
	if got, ok := StopOf(err); !ok || got != tr {
		t.Errorf("StopOf = (%v, %v), want (%v, true)", got, ok, tr)
	}
}

// The wanted names are what go test -v prints for the same t.Run calls.
func TestChildName(t *testing.T) {
	tr := NewT(&Suite{}, "TestX", "x_test.go:1")
	names := []string{
		"", "", "a", "a", "a#01", "a#02", "a#1", "a",
		"b#01", "b", "b",
		"d#-1", "d#-1",
		"c#00", "c", "#00", "",
		"x y\tz", "\x00\u200b", "日本",
	}
	want := []string{
		"TestX/#00", "TestX/#01", "TestX/a", "TestX/a#01", "TestX/a#01#01", "TestX/a#02", "TestX/a#1", "TestX/a#03",
		"TestX/b#01", "TestX/b", "TestX/b#02",
		"TestX/d#-1", "TestX/d#-1#01",
		"TestX/c#00", "TestX/c", "TestX/#00#01", "TestX/#02",
		`TestX/x_y_z`, `TestX/\x00\u200b`, "TestX/日本",
	}
	var got []string
	for _, n := range names {
		got = append(got, tr.childName(n))
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("subtest names mismatch (-want +got):\n%s", diff)
	}
}
