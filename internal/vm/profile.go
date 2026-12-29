package vm

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"go/token"
	"io"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/runtime"
)

// Profiler samples script call stacks: a clock goroutine advances a tick
// every period, and each VM checks the tick at its safepoints (function
// entry and loop back-edges). A VM that sees the tick moved records its
// current script stack, weighted by the ticks elapsed since its last
// check, so time spent inside a long host call lands on the script frame
// that made it. Time a goroutine spends parked (channel ops, select,
// host-call joins) is excluded — the VM resyncs its tick on unpark.
//
// The result is a pprof profile of script functions and lines; read it
// with `go tool pprof`.
type Profiler struct {
	period time.Duration
	tick   atomic.Uint64
	start  time.Time
	stop   chan struct{}
	// stopped freezes the tick: an engine keeps its profiler across runs,
	// and a VM moves the tick itself, so ending the clock is not enough.
	stopped atomic.Bool
	done    chan struct{}

	mu sync.Mutex
	// nodes holds every stack the profile has charged and the stacks they
	// extend, each once. order lists them as they were added, so a node
	// comes after the one it extends.
	nodes map[profKey]*profNode
	order []*profNode
	// counts holds exact per-function call counts — sampling cannot
	// answer how often a function ran (a 21M-call helper looks like
	// any other); the VMs count at frame entry. Keyed by chunk, not by
	// Function wrapper: OpEvalFragment builds a fresh Function per eval
	// over the same cached chunk, and a wrapper-keyed map would grow
	// with every eval.
	counts sync.Map // *bytecode.Chunk -> *profCount
	end    time.Time
}

// profNode is a script stack: the frame at its top and the stack below.
type profNode struct {
	profKey
	// ticks is the time charged to the stack. allocs is the interpreter
	// allocations made on it: each counted allocation site bumps the VM's
	// profAllocs, and the next safepoint charges the total to the stack it
	// sees.
	ticks, allocs int64
}

type profKey struct {
	up *profNode // nil for the outermost frame
	profFrame
}

type profFrame struct {
	fn  *runtime.Function
	pos token.Pos
}

// NewProfiler starts a profiler sampling every period (10ms if <= 0).
// Hand it to the VMs through Hooks.Prof, and call Stop when the run ends.
func NewProfiler(period time.Duration) *Profiler {
	if period <= 0 {
		period = 10 * time.Millisecond
	}
	p := &Profiler{
		period: period,
		start:  time.Now(),
		stop:   make(chan struct{}),
		done:   make(chan struct{}),
		nodes:  map[profKey]*profNode{},
	}
	p.tick.Store(1) // 0 marks a VM that has not checked in yet
	go p.clock()
	return p
}

func (p *Profiler) clock() {
	defer close(p.done)
	t := time.NewTicker(p.period)
	defer t.Stop()
	for {
		select {
		case <-p.stop:
			return
		case <-t.C:
			p.advance()
		}
	}
}

// advance moves the tick to the current time and returns it. The tick
// follows elapsed time rather than counting ticker fires: a ticker drops
// the fires its goroutine was scheduled too late for, and on a loaded
// machine (or one P) that loses most of the run.
func (p *Profiler) advance() uint64 {
	if p.stopped.Load() {
		return p.tick.Load()
	}
	now := 1 + uint64(time.Since(p.start)/p.period) // 0 marks a VM that has not checked in yet
	for {
		t := p.tick.Load()
		if now <= t {
			return t
		}
		if p.tick.CompareAndSwap(t, now) {
			return now
		}
	}
}

// Stop ends sampling; it is idempotent.
func (p *Profiler) Stop() {
	p.mu.Lock()
	if p.end.IsZero() {
		p.end = time.Now()
		p.stopped.Store(true)
		close(p.stop)
	}
	p.mu.Unlock()
	<-p.done
}

// profCheck is the safepoint hook: cheap when the tick has not moved.
func (v *VM) profCheck() {
	v.profCheckFlushing(true)
}

// profCheckNow is profCheck for a point where the innermost frame is
// about to change: it reads the time itself, because ticks a late clock
// delivers after the change would be charged to the wrong function.
func (v *VM) profCheckNow() {
	v.H.Prof.advance()
	v.profCheck()
}

func (v *VM) profCheckFlushing(alloc bool) {
	p := v.H.Prof
	// allocations flush at every safepoint, tick or not — they belong
	// to the stack that made them, not to a time interval.
	if alloc {
		v.profAllocFlush()
	}
	t := p.tick.Load()
	last := v.profTick
	if t == last {
		return
	}
	v.profTick = t
	if last == 0 {
		return // first check-in: no interval to attribute yet
	}
	p.charge(v, int64(t-last), 0)
}

// profAllocFlush charges the counted allocations since the last
// safepoint to the current stack.
func (v *VM) profAllocFlush() {
	if n := v.profAllocs; n > 0 {
		v.profAllocs = 0
		v.H.Prof.charge(v, 0, n)
	}
}

// profResync drops the ticks a goroutine spent blocked in a parked op.
// A host join parks even when it completes at once (locking a free
// mutex), and the op's own work is real run time — so only an op that
// spanned more than one tick counts as blocked. A real wait is charged
// at most one tick for this. Channel ops that are ready never park (see
// parkedSelect).
func (v *VM) profResync() {
	p := v.H.Prof
	if p == nil {
		return
	}
	// advance: a tick left stale by a late clock would be charged to
	// the frame at the next safepoint.
	if t := p.advance(); t-v.profTick > 1 {
		v.profTick = t
	}
}

type profCount struct {
	fn *runtime.Function // a representative, for the sample's location
	n  atomic.Int64
}

// countCall records one entry into fn — the exact call count the
// samples view cannot give.
func (p *Profiler) countCall(fn *runtime.Function, ch *bytecode.Chunk) {
	if c, ok := p.counts.Load(ch); ok {
		c.(*profCount).n.Add(1)
		return
	}
	c, _ := p.counts.LoadOrStore(ch, &profCount{fn: fn})
	c.(*profCount).n.Add(1)
}

// charge adds ticks and allocs to the stack v is running.
func (p *Profiler) charge(v *VM, ticks, allocs int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if n := p.stackLocked(v); n != nil {
		n.ticks += ticks
		n.allocs += allocs
	}
}

// stackLocked returns the node of v's script stack, nil when no script
// frame is on it. Each frame remembers the node of the stack below it in
// profUp, so only the frames pushed since the last charge are walked: a
// safepoint costs the same at any recursion depth. The caller holds mu.
func (p *Profiler) stackLocked(v *VM) *profNode {
	frames := v.frames
	known := v.profKnown()
	i := len(frames) - 1
	for i > 0 && (i > known || frames[i].profUp == nil) {
		i--
	}
	var n *profNode
	for ; i >= 0 && i < len(frames); i++ {
		f := frames[i]
		if i > 0 && i <= known && f.profUp != nil {
			n = f.profUp
		} else {
			f.profUp = n
		}
		if f.sentinel || f.fn == nil {
			continue
		}
		pf := profFrame{fn: f.fn, pos: f.pos()}
		if !pf.pos.IsValid() && f.fn.Decl != nil {
			pf.pos = f.fn.Decl.Pos() // sampled at entry, before any instruction
		}
		n = p.nodeLocked(profKey{up: n, profFrame: pf})
	}
	return n
}

func (p *Profiler) nodeLocked(k profKey) *profNode {
	n := p.nodes[k]
	if n == nil {
		n = &profNode{profKey: k}
		p.nodes[k] = n
		p.order = append(p.order, n)
	}
	return n
}

// profBody is a frame running the body of its range-over-func loop. It
// moves its ip below the producer's frames, which stay on the stack.
type profBody struct {
	frame int // index in v.frames
	ip    int // when the stack was last walked
}

// profEnterBody notes that v.frames[i] starts a range-over-func body;
// profLeaveBody ends the one entered last.
func (v *VM) profEnterBody(i int) {
	v.profBodies = append(v.profBodies, profBody{frame: i, ip: -1})
}

func (v *VM) profLeaveBody() {
	last := len(v.profBodies) - 1
	i := v.profBodies[last].frame
	v.profBodies = v.profBodies[:last]
	if !v.profMoved || i < v.profMovedAt {
		v.profMoved, v.profMovedAt = true, i
	}
}

// profKnown returns the index of the last frame whose profUp still holds:
// above a frame that moved while it was not the innermost one, the
// remembered stacks have its old position. It counts the moves as seen, so
// the caller must walk every frame above.
func (v *VM) profKnown() int {
	known := len(v.frames)
	if v.profMoved {
		known, v.profMoved = min(known, v.profMovedAt), false
	}
	for i := range v.profBodies {
		b := &v.profBodies[i]
		if b.frame < len(v.frames) && v.frames[b.frame].ip != b.ip {
			b.ip = v.frames[b.frame].ip
			known = min(known, b.frame)
		}
	}
	return known
}

// WriteTo writes the samples as a gzipped pprof profile with sample
// types samples/count, calls/count, allocs/count and time/nanoseconds
// — calls are exact per-function call counts (one one-frame sample at
// each declaration) and allocs counted interpreter allocations
// attributed to the script stack. time lists last so plain
// `pprof -top` keeps its documented time-first reading. Call it after
// Stop.
func (p *Profiler) WriteTo(w io.Writer) (int64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	end := p.end
	if end.IsZero() {
		end = time.Now()
	}
	b := newProfBuilder()
	// time must list last: `pprof -top` without -sample_index sorts by
	// the final sample type, and the documented reading is time-first.
	b.valueType(1, "samples", "count")
	b.valueType(1, "calls", "count")
	b.valueType(1, "allocs", "count")
	b.valueType(1, "time", "nanoseconds")
	locOf := make(map[*profNode]uint64, len(p.order))
	var locs []uint64
	for _, n := range p.order {
		locOf[n] = b.location(n.profFrame)
		if n.ticks == 0 && n.allocs == 0 {
			continue
		}
		locs = locs[:0]
		for s := n; s != nil; s = s.up {
			locs = append(locs, locOf[s])
		}
		b.sample(locs, n.ticks, 0, n.allocs, n.ticks*p.period.Nanoseconds())
	}
	// exact call counts land as one-frame samples at each function's
	// declaration — `-calls` ranks them; the stack view is unchanged.
	p.counts.Range(func(_, c any) bool {
		pc := c.(*profCount)
		var pos token.Pos
		if pc.fn.Decl != nil {
			pos = pc.fn.Decl.Pos()
		}
		b.sample([]uint64{b.location(profFrame{fn: pc.fn, pos: pos})}, 0, pc.n.Load(), 0, 0)
		return true
	})
	b.flushTables()
	b.int(9, p.start.UnixNano())
	b.int(10, end.Sub(p.start).Nanoseconds())
	b.valueType(11, "wall", "nanoseconds")
	b.int(12, p.period.Nanoseconds())
	b.strings()

	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	if _, err := zw.Write(b.buf.Bytes()); err != nil {
		return 0, err
	}
	if err := zw.Close(); err != nil {
		return 0, err
	}
	return out.WriteTo(w)
}

// profBuilder hand-encodes the pprof protobuf (profile.proto): the
// format is small enough that a dependency is not worth it.
type profBuilder struct {
	buf     bytes.Buffer
	strs    []string
	strIdx  map[string]int64
	funcs   map[[2]string]uint64 // name, file -> id
	locs    map[[3]string]uint64 // name, file, line -> id
	funcBuf bytes.Buffer
	locBuf  bytes.Buffer
}

func newProfBuilder() *profBuilder {
	return &profBuilder{
		strs:   []string{""},
		strIdx: map[string]int64{"": 0},
		funcs:  map[[2]string]uint64{},
		locs:   map[[3]string]uint64{},
	}
}

func (b *profBuilder) str(s string) int64 {
	if i, ok := b.strIdx[s]; ok {
		return i
	}
	i := int64(len(b.strs))
	b.strs = append(b.strs, s)
	b.strIdx[s] = i
	return i
}

func (b *profBuilder) location(f profFrame) uint64 {
	name := profFuncName(f.fn)
	file, line := "", 0
	if f.fn.Pkg != nil && f.fn.Pkg.Fset != nil && f.pos.IsValid() {
		p := f.fn.Pkg.Fset.Position(f.pos)
		file, line = p.Filename, p.Line
	}
	lk := [3]string{name, file, strconv.Itoa(line)}
	if id, ok := b.locs[lk]; ok {
		return id
	}
	fk := [2]string{name, file}
	fid, ok := b.funcs[fk]
	if !ok {
		fid = uint64(len(b.funcs) + 1)
		b.funcs[fk] = fid
		var m bytes.Buffer
		protoUint(&m, 1, fid)
		protoUint(&m, 2, uint64(b.str(name)))
		protoUint(&m, 3, uint64(b.str(name)))
		protoUint(&m, 4, uint64(b.str(file)))
		protoBytes(&b.funcBuf, 5, m.Bytes())
	}
	id := uint64(len(b.locs) + 1)
	b.locs[lk] = id
	var ln bytes.Buffer
	protoUint(&ln, 1, fid)
	protoUint(&ln, 2, uint64(line))
	var m bytes.Buffer
	protoUint(&m, 1, id)
	protoBytes(&m, 4, ln.Bytes())
	protoBytes(&b.locBuf, 4, m.Bytes())
	return id
}

func (b *profBuilder) valueType(field int, typ, unit string) {
	var m bytes.Buffer
	protoUint(&m, 1, uint64(b.str(typ)))
	protoUint(&m, 2, uint64(b.str(unit)))
	protoBytes(&b.buf, field, m.Bytes())
}

func (b *profBuilder) sample(locs []uint64, vals ...int64) {
	var m, packed bytes.Buffer
	for _, l := range locs {
		packed.Write(binary.AppendUvarint(nil, l))
	}
	protoBytes(&m, 1, packed.Bytes())
	packed.Reset()
	for _, v := range vals {
		packed.Write(binary.AppendUvarint(nil, uint64(v)))
	}
	protoBytes(&m, 2, packed.Bytes())
	protoBytes(&b.buf, 2, m.Bytes())
}

func (b *profBuilder) flushTables() {
	b.buf.Write(b.locBuf.Bytes())
	b.buf.Write(b.funcBuf.Bytes())
}

func (b *profBuilder) int(field int, v int64) { protoUint(&b.buf, field, uint64(v)) }

func (b *profBuilder) strings() {
	for _, s := range b.strs {
		protoBytes(&b.buf, 6, []byte(s))
	}
}

func protoUint(w *bytes.Buffer, field int, v uint64) {
	w.Write(binary.AppendUvarint(nil, uint64(field)<<3))
	w.Write(binary.AppendUvarint(nil, v))
}

func protoBytes(w *bytes.Buffer, field int, data []byte) {
	w.Write(binary.AppendUvarint(nil, uint64(field)<<3|2))
	w.Write(binary.AppendUvarint(nil, uint64(len(data))))
	w.Write(data)
}

// profFuncName qualifies a script function the way Go's pprof names
// functions: `main.fib`, `example.com/p.(*T).M`, `main.distance.func1`.
func profFuncName(fn *runtime.Function) string {
	name := fn.Name
	if fn.Pkg != nil {
		// closures are named `<pkg>.<outer>.funcN`; requalify below
		name = strings.TrimPrefix(name, fn.Pkg.Name+".")
	}
	if fn.Recv != "" {
		recv := fn.Recv
		if fn.PtrRecv {
			recv = "(*" + recv + ")"
		}
		name = recv + "." + strings.TrimPrefix(name, fn.Recv+".")
	}
	if fn.Pkg == nil {
		return name
	}
	if fn.Pkg.Name == "main" {
		return "main." + name
	}
	if fn.Pkg.Path != "" {
		return fn.Pkg.Path + "." + name
	}
	return name
}
