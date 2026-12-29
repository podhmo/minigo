package vm

import (
	"fmt"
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
		period: time.Hour,
		start:  time.Now(),
		stop:   make(chan struct{}),
		done:   make(chan struct{}),
		nodes:  map[profKey]*profNode{},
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
	for _, n := range p.order {
		if n.ticks > 0 {
			got[n.fn.Name] = true
		}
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

// profTestFrame has an instruction at pos and at each of the 3 positions
// after it.
func profTestFrame(name string, pos token.Pos) *frame {
	ch := &bytecode.Chunk{}
	for i := range token.Pos(4) {
		ch.Code = append(ch.Code, bytecode.Instruction{Pos: pos + i})
	}
	return &frame{fn: &runtime.Function{Name: name}, ch: ch, ip: 1}
}

type stackCharge struct {
	Stack         string // function:position, outermost first
	Ticks, Allocs int64
}

func charges(p *Profiler) []stackCharge {
	var got []stackCharge
	for _, n := range p.order {
		if n.ticks == 0 && n.allocs == 0 {
			continue
		}
		c := stackCharge{Ticks: n.ticks, Allocs: n.allocs}
		for ; n != nil; n = n.up {
			c.Stack = fmt.Sprintf(" %s:%d", n.fn.Name, n.pos) + c.Stack
		}
		c.Stack = c.Stack[1:]
		got = append(got, c)
	}
	return got
}

// TestProfilerCharge: each charge lands on the stack of its moment, however
// the frames below it were pushed, popped or moved since the last one.
func TestProfilerCharge(t *testing.T) {
	p := testProfiler()
	v := &VM{H: Hooks{Prof: p}}
	fr := profTestFrame
	root, mid, leaf := fr("root", 10), fr("mid", 20), fr("leaf", 30)
	v.pushFrame(root)
	v.pushFrame(mid)
	v.pushFrame(leaf)
	p.charge(v, 1, 0)
	leaf.ip = 2
	p.charge(v, 0, 2)
	leaf.ip = 1
	p.charge(v, 3, 4) // the first stack again

	// the caller moves on and calls the same frame object again
	v.framesPop()
	mid.ip = 2
	v.pushFrame(leaf)
	p.charge(v, 5, 0)
	v.framesPop()
	v.framesPop()
	p.charge(v, 6, 0)

	// a deferred host call has no line of its own
	v.pushFrame(&frame{fn: &runtime.Function{Name: "host"}, sentinel: true})
	p.charge(v, 7, 0)
	v.framesPop()

	want := []stackCharge{
		{Stack: "root:10", Ticks: 13},
		{Stack: "root:10 mid:20 leaf:30", Ticks: 4, Allocs: 4},
		{Stack: "root:10 mid:20 leaf:31", Allocs: 2},
		{Stack: "root:10 mid:21 leaf:30", Ticks: 5},
	}
	if diff := cmp.Diff(want, charges(p)); diff != "" {
		t.Errorf("charged stacks (-want +got):\n%s", diff)
	}
}

// TestProfilerChargeRangeFuncBody: the body of a range-over-func loop runs
// in the loop's own frame while the producer's frames stay above it, so
// they must not keep the position that the loop had before.
func TestProfilerChargeRangeFuncBody(t *testing.T) {
	p := testProfiler()
	v := &VM{H: Hooks{Prof: p}}
	fr := profTestFrame
	loop, outer, inner, callee := fr("loop", 10), fr("outer", 20), fr("inner", 30), fr("callee", 40)
	v.pushFrame(loop)
	v.pushFrame(outer)
	v.pushFrame(inner)
	p.charge(v, 1, 0)

	v.profEnterBody(0)
	loop.ip = 2
	p.charge(v, 2, 0)
	v.pushFrame(callee)
	p.charge(v, 3, 0)
	v.framesPop()
	loop.ip = 3
	p.charge(v, 4, 0)
	loop.ip = 4 // moved, and the body ends before the next charge
	v.profLeaveBody()
	p.charge(v, 5, 0)
	p.charge(v, 6, 0)

	want := []stackCharge{
		{Stack: "loop:10 outer:20 inner:30", Ticks: 1},
		{Stack: "loop:11 outer:20 inner:30", Ticks: 2},
		{Stack: "loop:11 outer:20 inner:30 callee:40", Ticks: 3},
		{Stack: "loop:12 outer:20 inner:30", Ticks: 4},
		{Stack: "loop:13 outer:20 inner:30", Ticks: 11},
	}
	if diff := cmp.Diff(want, charges(p)); diff != "" {
		t.Errorf("charged stacks (-want +got):\n%s", diff)
	}
}

// TestProfilerRepeatedChargeAllocation: charging a stack the profile has
// seen does not allocate.
func TestProfilerRepeatedChargeAllocation(t *testing.T) {
	p := testProfiler()
	v := &VM{H: Hooks{Prof: p}}
	v.pushFrame(&frame{
		fn: &runtime.Function{Name: "hot"},
		ch: &bytecode.Chunk{Code: []bytecode.Instruction{{Pos: 10}}},
		ip: 1,
	})
	p.charge(v, 0, 1)
	if n := testing.AllocsPerRun(100, func() { p.charge(v, 0, 1) }); n != 0 {
		t.Errorf("repeated stack charge allocations = %v, want 0", n)
	}
}
