package vm

import (
	"go/token"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/runtime"
)

// testProfiler has no clock goroutine: every tick is as late as it gets.
// The period outlasts any test, so time passes only through pass and a
// slow machine adds no tick of its own.
func testProfiler() *Profiler {
	p := &Profiler{
		period:  time.Hour,
		start:   time.Now(),
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
		samples: map[string]*profSample{},
		fnIDs:   map[*runtime.Function]uint64{},
		allocs:  map[string]*profSample{},
	}
	p.tick.Store(1)
	close(p.done)
	return p
}

// pass lets n periods go by.
func pass(p *Profiler, n int) {
	p.start = p.start.Add(-time.Duration(n) * p.period)
}

func sampledFuncs(p *Profiler) map[string]bool {
	got := map[string]bool{}
	for _, s := range p.samples {
		got[s.stack[0].fn.Name] = true
	}
	return got
}

// TestProfilerLateClock: ticks the clock has not delivered when a function
// returns are still charged to that function.
func TestProfilerLateClock(t *testing.T) {
	p := testProfiler()
	v := &VM{H: Hooks{Prof: p}}
	fr := func(name string) *frame {
		return &frame{fn: &runtime.Function{Name: name}, ch: &bytecode.Chunk{}}
	}
	v.frames = []*frame{fr("work")}
	v.profCheckNow() // first check-in
	pass(p, 20)
	v.profCheckNow() // work returns
	v.frames = []*frame{fr("wait")}
	v.profResync()
	v.profCheck()
	if diff := cmp.Diff(map[string]bool{"work": true}, sampledFuncs(p)); diff != "" {
		t.Errorf("sampled functions (-want +got):\n%s", diff)
	}
}

// TestProfilerStopFreezesTick: a VM that runs after Stop moves the tick no
// further, so it adds no time to the finished profile.
func TestProfilerStopFreezesTick(t *testing.T) {
	p := testProfiler()
	p.Stop()
	want := p.tick.Load()
	pass(p, 5)
	if diff := cmp.Diff(want, p.advance()); diff != "" {
		t.Errorf("tick after Stop (-want +got):\n%s", diff)
	}
}

// TestProfilerChargeCopiesNewStacks: scratch reuse must not let a later
// scan rewrite the stack stored for an earlier key.
func TestProfilerChargeCopiesNewStacks(t *testing.T) {
	p := testProfiler()
	fr := func(name string, pos token.Pos) *frame {
		return &frame{
			fn: &runtime.Function{Name: name},
			ch: &bytecode.Chunk{Code: []bytecode.Instruction{{Pos: pos}}},
			ip: 1,
		}
	}
	outerA, innerA := fr("outerA", 10), fr("innerA", 20)
	outerB, innerB := fr("outerB", 30), fr("innerB", 40)
	framesA := []*frame{outerA, innerA}
	framesB := []*frame{outerB, innerB}
	p.record(framesA, 1)
	p.record(framesB, 1)
	p.record(framesA, 2)
	got := map[string]int64{}
	for _, s := range p.samples {
		got[s.stack[0].fn.Name] += s.n
	}
	want := map[string]int64{"innerA": 3, "innerB": 1}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("sample counts by innermost function (-want +got):\n%s", diff)
	}
}

// TestProfilerRepeatedChargeAllocation: a hot repeated stack reuses the
// profiler's scan scratch, so charging it does not allocate per safepoint.
func TestProfilerRepeatedChargeAllocation(t *testing.T) {
	p := testProfiler()
	fr := &frame{
		fn: &runtime.Function{Name: "hot"},
		ch: &bytecode.Chunk{Code: []bytecode.Instruction{{Pos: 10}}},
		ip: 1,
	}
	frames := []*frame{fr}
	p.recordAlloc(frames, 1) // fill both scratch capacity and the map entry
	if n := testing.AllocsPerRun(100, func() { p.recordAlloc(frames, 1) }); n != 0 {
		t.Errorf("repeated stack charge allocations = %v, want 0", n)
	}
}

func TestProfilerTimeAndAllocSamplesStayIndependent(t *testing.T) {
	p := testProfiler()
	fr := func(name string, pos token.Pos) *frame {
		return &frame{
			fn: &runtime.Function{Name: name},
			ch: &bytecode.Chunk{Code: []bytecode.Instruction{{Pos: pos}}},
			ip: 1,
		}
	}
	root, mid, leaf := fr("root", 10), fr("mid", 20), fr("leaf", 30)
	deep := []*frame{root, mid, leaf}
	shallow := []*frame{root}

	p.record(deep, 1)
	p.recordAlloc(deep, 2)
	p.record(shallow, 3)
	p.recordAlloc(shallow, 4)
	p.record(deep, 5)
	p.recordAlloc(deep, 6)

	byDepth := func(m map[string]*profSample, depth int) *profSample {
		t.Helper()
		var got *profSample
		for _, s := range m {
			if len(s.stack) == depth {
				if got != nil {
					t.Fatalf("duplicate samples at depth %d", depth)
				}
				got = s
			}
		}
		if got == nil {
			t.Fatalf("no sample at depth %d", depth)
		}
		return got
	}
	names := func(s *profSample) []string {
		out := make([]string, len(s.stack))
		for i, pf := range s.stack {
			out[i] = pf.fn.Name
		}
		return out
	}

	timeDeep, timeShallow := byDepth(p.samples, 3), byDepth(p.samples, 1)
	allocDeep, allocShallow := byDepth(p.allocs, 3), byDepth(p.allocs, 1)
	if diff := cmp.Diff([]string{"leaf", "mid", "root"}, names(timeDeep)); diff != "" {
		t.Errorf("time deep stack (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"leaf", "mid", "root"}, names(allocDeep)); diff != "" {
		t.Errorf("alloc deep stack (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(int64(6), timeDeep.n); diff != "" {
		t.Errorf("time deep count (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(int64(8), allocDeep.n); diff != "" {
		t.Errorf("alloc deep count (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(int64(3), timeShallow.n); diff != "" {
		t.Errorf("time shallow count (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(int64(4), allocShallow.n); diff != "" {
		t.Errorf("alloc shallow count (-want +got):\n%s", diff)
	}
	if &timeDeep.stack[0] == &allocDeep.stack[0] {
		t.Error("time and allocation samples share one stack backing array")
	}
}
