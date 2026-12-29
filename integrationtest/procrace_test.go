package integrationtest

import (
	"context"
	goruntime "runtime"
	"sync"
	"testing"
	"time"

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

// TestScriptContextOutlivesCall cancels a context of the script in a later
// Call than the one that derived contexts from it. Package context then asks
// the parent on a goroutine of its own, after the first process has ended.
func TestScriptContextOutlivesCall(t *testing.T) {
	e := newEngine(t)
	pkg, err := e.Package(context.Background(), "../testdata/pkgvarcallback")
	if err != nil {
		t.Fatal(err)
	}
	before := goruntime.NumGoroutine()
	if _, err := e.Call(context.Background(), pkg, "Derive", int64(100)); err != nil {
		t.Fatal(err)
	}
	// the canceled contexts leave nothing behind
	for range 100 {
		if goruntime.NumGoroutine() < before+10 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if n := goruntime.NumGoroutine(); n >= before+10 {
		t.Errorf("%d goroutines, %d before", n, before)
	}
	got, err := e.Call(context.Background(), pkg, "Cancel")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff("context canceled", got); diff != "" {
		t.Errorf("Cancel mismatch (-want +got):\n%s", diff)
	}
}

// TestScriptContextAskedInLaterCall keeps a host context whose parent is a
// script value. The parent is asked in a later Call, by the process of that.
func TestScriptContextAskedInLaterCall(t *testing.T) {
	e := newEngine(t)
	pkg, err := e.Package(context.Background(), "../testdata/pkgvarcallback")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Call(context.Background(), pkg, "Hold"); err != nil {
		t.Fatal(err)
	}
	got, err := e.Call(context.Background(), pkg, "Expire")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff("true true true truev", got); diff != "" {
		t.Errorf("Expire mismatch (-want +got):\n%s", diff)
	}
}

// TestHostStreamOutlivesCall reads and writes host streams that an earlier
// Call made over readers and writers of the script.
func TestHostStreamOutlivesCall(t *testing.T) {
	e := newEngine(t)
	pkg, err := e.Package(context.Background(), "../testdata/flatecalls")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Call(context.Background(), pkg, "Open"); err != nil {
		t.Fatal(err)
	}
	got, err := e.Call(context.Background(), pkg, "Use")
	if err != nil {
		t.Fatal(err)
	}
	want := "true <nil>,true <nil>,true <nil>,true <nil>,true,true,true,true"
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Use mismatch (-want +got):\n%s", diff)
	}
}
