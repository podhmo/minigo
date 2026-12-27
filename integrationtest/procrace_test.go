package integrationtest

import (
	"context"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestHostCallbackRacesProcRelease fires a host callback
// (context.AfterFunc) on a foreign goroutine right as the run that armed
// it ends: the callback's Call checks the VM's process while the run's
// ReleaseProc clears it. The window is narrow, so several goroutines
// repeat it; the race detector (go test -race, CI's race-test) is what
// fails when the process pointer is read unsynchronized.
func TestHostCallbackRacesProcRelease(t *testing.T) {
	e := newEngine(t)
	pkg, err := e.Package(context.Background(), "../testdata/procrace")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 300 {
				got, err := e.Call(context.Background(), pkg, "CancelThenReturn")
				if err != nil {
					t.Error(err)
					return
				}
				if diff := cmp.Diff("ok", got); diff != "" {
					t.Errorf("CancelThenReturn mismatch (-want +got):\n%s", diff)
					return
				}
			}
		})
	}
	wg.Wait()
}

// TestReflectValueOutlivesCall calls script functions through reflect
// values that an earlier Call stored in package variables. That Call's
// process has ended, so they have to run in the process of the caller.
func TestReflectValueOutlivesCall(t *testing.T) {
	e := newEngine(t)
	pkg, err := e.Package(context.Background(), "../testdata/concurrencystress")
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		got, err := e.Call(context.Background(), pkg, "Reflect")
		if err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
		if diff := cmp.Diff("level,func,level,level", got); diff != "" {
			t.Errorf("call %d mismatch (-want +got):\n%s", i, diff)
		}
	}
}

// TestPackageVarCallbackOutlivesCall calls script functions that host values
// in package variables hold, such as the New of a sync.Pool. The process that
// initialized the variables has ended by the second call.
func TestPackageVarCallbackOutlivesCall(t *testing.T) {
	e := newEngine(t)
	pkg, err := e.Package(context.Background(), "../testdata/pkgvarcallback")
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		got, err := e.Call(context.Background(), pkg, "Use")
		if err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
		if diff := cmp.Diff("7 0 42", got); diff != "" {
			t.Errorf("call %d mismatch (-want +got):\n%s", i, diff)
		}
	}
}
