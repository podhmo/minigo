package integrationtest

import (
	"context"
	goruntime "runtime"
	"testing"
)

// TestGenericCallsKeepNothing checks that a call of a generic function
// neither copies its slice argument nor leaves types behind in the engine.
func TestGenericCallsKeepNothing(t *testing.T) {
	const size, calls = 1 << 16, 2000
	e := newEngine(t)
	ctx := context.Background()
	pkg, err := e.Package(ctx, "../testdata/genericcalls")
	if err != nil {
		t.Fatal(err)
	}
	run := func(n int64) {
		if _, err := e.Call(ctx, pkg, "Run", int64(size), n); err != nil {
			t.Fatal(err)
		}
	}
	mem := func() (m goruntime.MemStats) {
		goruntime.GC()
		goruntime.ReadMemStats(&m)
		return m
	}
	run(10)
	before := mem()
	run(calls)
	after := mem()
	goruntime.KeepAlive(e)
	if got := after.TotalAlloc - before.TotalAlloc; got > calls*8<<10 {
		t.Errorf("%d calls allocated %d MB", calls, got>>20)
	}
	if got := int64(after.HeapAlloc) - int64(before.HeapAlloc); got > calls*100 {
		t.Errorf("%d calls left %d KB behind", calls, got>>10)
	}
}
