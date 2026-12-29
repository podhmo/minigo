package goruntime

import (
	crand "crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	goruntime "runtime"
	"strings"
	"sync"

	"github.com/podhmo/minigo/internal/inputlog"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
	stdcontext "github.com/podhmo/minigo/internal/stdlib/context"
	"github.com/podhmo/minigo/internal/vm"
)

var (
	memStatsOnce     sync.Once
	memStatsSnapshot goruntime.MemStats
)

func Install(bind stdlib.Bind, h stdlib.Helpers) {
	bind("runtime", map[string]runtime.Value{
		"GOOS":   goruntime.GOOS,
		"GOARCH": goruntime.GOARCH,
		"NumGoroutine": h.Fn("runtime.NumGoroutine", func(a []any) (any, error) {
			return goruntime.NumGoroutine(), nil
		}, goruntime.NumGoroutine),
		"Gosched": h.Fn("runtime.Gosched", func(a []any) (any, error) {
			goruntime.Gosched()
			return nil, nil
		}, goruntime.Gosched),
		"Goexit": &runtime.BuiltinFunc{Name: "runtime.Goexit", Fn: func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
			return nil, runtime.GoexitError{}
		}},
		"NumCPU": h.Fn("runtime.NumCPU", func(a []any) (any, error) { return goruntime.NumCPU(), nil }, goruntime.NumCPU),
		"GOMAXPROCS": &runtime.BuiltinFunc{Name: "runtime.GOMAXPROCS", Fn: func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			// read-only on the script side: GOMAXPROCS(0) reports the
			// current setting without mutating the host process's
			// parallelism.
			return int64(goruntime.GOMAXPROCS(0)), nil
		}},
		"Version":  h.Fn("runtime.Version", func(a []any) (any, error) { return goruntime.Version(), nil }, goruntime.Version),
		"GC":       h.Fn("runtime.GC", func(a []any) (any, error) { return nil, nil }, goruntime.GC),
		"Compiler": "gc",
		// A goroutine of the script has no thread that it could be tied to.
		"LockOSThread":       h.Fn("runtime.LockOSThread", func(a []any) (any, error) { return nil, nil }, goruntime.LockOSThread),
		"UnlockOSThread":     h.Fn("runtime.UnlockOSThread", func(a []any) (any, error) { return nil, nil }, goruntime.UnlockOSThread),
		"NumCgoCall":         h.Fn("runtime.NumCgoCall", func(a []any) (any, error) { return int64(0), nil }, goruntime.NumCgoCall),
		"TypeAssertionError": stdlib.HostType("runtime.TypeAssertionError", func() any { return &runtime.TypeAssertionError{} }),
		"PanicNilError":      stdlib.HostType("runtime.PanicNilError", func() any { return &runtime.PanicNilError{} }),
		// //go:linkname targets other packages wire to (maphash's
		// runtime_rand/runtime_memhash): unexported, so only reachable
		// through the linkname hook. rand feeds seed generation;
		// memhash is a deterministic byte-span hash keyed by seed —
		// gc's aeshash is process-random anyway, so parity lives in the
		// contract (same input, same hash), not the value.
		"rand": h.Fn("runtime.rand", func([]any) (any, error) {
			var b [8]byte
			if _, err := crand.Read(b[:]); err != nil {
				return nil, err
			}
			return binary.LittleEndian.Uint64(b[:]), nil
		}, (func() uint64)(nil)),
		// the coroutine leaves iter.Pull/Pull2 linkname to: a coro is a
		// rendezvous holding exactly one parked goroutine — coroswitch
		// releases the one parked inside and parks the caller, so the
		// seq worker and the next/stop caller alternate control.
		"newcoro": &runtime.BuiltinFunc{Name: "runtime.newcoro", RetainsArgs: true, Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("runtime.newcoro needs 1 arg, got %d", len(args))
			}
			c := &stdcontext.ScriptCoro{Ch: make(chan struct{})}
			cv := &runtime.GoValue{V: c}
			// the worker parks in c before running f like gc's
			// coroutine does, and its exit releases whoever is parked
			// in c — coroexit's half-switch that does not park itself.
			// Both parks are registered channel ops, so the rendezvous
			// counts toward deadlock detection and a process ending
			// unwinds a parked side with procExit instead of leaking it.
			vc.Spawn(&runtime.BuiltinFunc{Name: "runtime.newcoro worker", Fn: func(wc runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
				defer func() { vm.ParkedChanSend(wc, c.Ch) }()
				vm.ParkedChanRecv(wc, c.Ch)
				_, err := wc.Call(args[0], []runtime.Value{cv})
				return nil, err
			}}, nil)
			return cv, nil
		}},
		"coroswitch": &runtime.BuiltinFunc{Name: "runtime.coroswitch", Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("runtime.coroswitch needs 1 arg, got %d", len(args))
			}
			c, ok := hostbridge.GoNative(args[0]).(*stdcontext.ScriptCoro)
			if !ok {
				return nil, fmt.Errorf("runtime.coroswitch needs a *coro, got %T", hostbridge.GoNative(args[0]))
			}
			vm.ParkedChanSend(vc, c.Ch) // release the goroutine parked in c…
			vm.ParkedChanRecv(vc, c.Ch) // …and become it
			return nil, nil
		}},
		"memhash": &runtime.BuiltinFunc{Name: "runtime.memhash", Fn: func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 3 {
				return nil, fmt.Errorf("runtime.memhash needs 3 args, got %d", len(args))
			}
			elems, err := stdlib.UnsafeElems(args[0], args[2])
			if err != nil {
				return nil, err
			}
			// FNV-1a over the byte span, keyed by the seed and put
			// through a murmur-style finalizer.
			h := uint64(stdlib.Int64Of(hostbridge.GoNative(args[1]))) ^ 14695981039346656037
			for _, el := range elems {
				h ^= uint64(stdlib.Int64Of(hostbridge.GoNative(el))) & 0xFF
				h *= 1099511628211
			}
			h ^= h >> 33
			h *= 0xff51afd7ed558ccd
			h ^= h >> 33
			h *= 0xc4ceb9fe1a85ec53
			h ^= h >> 33
			return uintptr(h), nil
		}},
		// runtime.GOROOT is deprecated for the host; report the env's
		// root, falling back to `go env GOROOT` like go/build does.
		"GOROOT": h.Fn("runtime.GOROOT", func(a []any) (any, error) {
			inputlog.Env("GOROOT")
			if gr := os.Getenv("GOROOT"); gr != "" {
				return gr, nil
			}
			out, err := exec.Command("go", "env", "GOROOT").Output()
			if err != nil {
				return "", err
			}
			return strings.TrimSpace(string(out)), nil
		}),
		// a debugger trap is a no-op for the interpreter — the program
		// just continues, which is what these tests rely on.
		"Breakpoint": h.Fn("runtime.Breakpoint", func(a []any) (any, error) { return nil, nil }),
		// no GC: registering a finalizer is accepted but never fires —
		// same observable behavior as a run with no GC pressure.
		"SetFinalizer": h.Fn("runtime.SetFinalizer", func(a []any) (any, error) {
			if len(a) != 2 {
				return nil, errors.New("runtime.SetFinalizer needs 2 args")
			}
			return nil, nil
		}),
		// AddCleanup is inert like SetFinalizer: the cleanup never fires
		// without a GC, so the call only has to hand back a Cleanup
		// handle whose Stop is a no-op (weak.Make-based registrars like
		// Songmu/flagx call it once per FlagSet).
		"AddCleanup": h.Fn("runtime.AddCleanup", func(a []any) (any, error) {
			if len(a) != 3 {
				return nil, fmt.Errorf("runtime.AddCleanup needs 3 args, got %d", len(a))
			}
			return &runtime.GoValue{V: CleanupHandle{}}, nil
		}),
		"Cleanup":        stdlib.HostType("runtime.Cleanup", func() any { return CleanupHandle{} }),
		"MemProfileRate": &runtime.Cell{Elem: int64(512 * 1024)},
		// liveness hints and heap profiling have no GC to act on —
		// KeepAlive is a no-op; MemProfile reports no records.
		"KeepAlive": h.Fn("runtime.KeepAlive", func(a []any) (any, error) { return nil, nil }, goruntime.KeepAlive),
		"MemProfile": &runtime.BuiltinFunc{Name: "runtime.MemProfile", Fn: func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			return &runtime.Tuple{Elems: []runtime.Value{int64(0), true}}, nil
		}},
		"MemProfileRecord": &runtime.TypeDef{
			Name: "runtime.MemProfileRecord", Kind: runtime.KindStruct,
			Fields: []string{"AllocBytes", "FreeBytes", "AllocObjects", "FreeObjects"},
		},
		"Error":    stdlib.InterfaceType[goruntime.Error]("runtime.Error"),
		"MemStats": stdlib.HostType("runtime.MemStats", func() any { return &goruntime.MemStats{} }),
		// the engine's own package handle — scripts get *runtime.Package
		// values from inspect.DirOf/Current; the typedef lets them spell
		// that type in signatures and asserts with one identity.
		"Package": stdlib.HostType("runtime.Package", func() any { return &runtime.Package{} }),
		"ReadMemStats": h.Fn("runtime.ReadMemStats", func(a []any) (any, error) {
			m, ok := a[0].(*goruntime.MemStats)
			if !ok {
				return nil, fmt.Errorf("ReadMemStats needs *runtime.MemStats, got %T", a[0])
			}
			// Serving the host allocator's counters leaks interpreter
			// activity into script assertions: any delta check
			// (`n0 != m.Mallocs`) false-positives and depends on GC
			// timing. minigo exposes no per-script heap accounting, so
			// fill one snapshot and serve it thereafter — every delta
			// reads as 0 and sanity checks like `m.Sys > 0` still hold.
			memStatsOnce.Do(func() { goruntime.ReadMemStats(&memStatsSnapshot) })
			*m = memStatsSnapshot
			return nil, nil
		}),
		"Caller": &runtime.BuiltinFunc{Name: "runtime.Caller", Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) < 1 {
				return nil, errors.New("runtime.Caller needs 1 arg")
			}
			// pcs is top-first: index 0 is the innermost live frame —
			// the builtin's own call site, which is Caller(0) in Go.
			skip := stdlib.IntOf(hostbridge.GoNative(args[0]))
			pcs := vc.CallerPCs()
			if skip < 0 || skip >= len(pcs) {
				return &runtime.Tuple{Elems: []runtime.Value{int64(0), "", int64(0), false}}, nil
			}
			pc := pcs[skip]
			s, _ := vc.CallerFrame(pc)
			return &runtime.Tuple{Elems: []runtime.Value{int64(pc), s.File, int64(s.Line), true}}, nil
		}},
		// Stack formats the calling goroutine only: all=true adds no other
		// goroutine, as each script goroutine runs on its own VM.
		"Stack": &runtime.BuiltinFunc{Name: "runtime.Stack", Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("runtime.Stack needs 2 args, got %d", len(args))
			}
			var sb strings.Builder
			sb.WriteString("goroutine 1 [running]:\n")
			if l, ok := vc.(runtime.CallSiteLister); ok {
				for _, s := range l.CallSites() {
					fmt.Fprintf(&sb, "%s(...)\n\t%s:%d\n", s.Name, s.File, s.Line)
				}
			}
			trace := sb.String()
			if _, rv, ok := hostbridge.HostSliceOf(args[0]); ok && rv.Type().Elem().Kind() == reflect.Uint8 {
				return int64(copy(rv.Bytes(), trace)), nil // a named host slice such as net.IP
			}
			buf, ok := runtime.Unwrap(args[0]).(*runtime.Slice)
			if !ok {
				return int64(0), nil // a nil buf has no room
			}
			n := min(len(trace), int(buf.Len()))
			for i := range n {
				buf.SetElem(int64(i), int64(trace[i]))
			}
			return int64(n), nil
		}},
		"Frame":  stdlib.HostType("runtime.Frame", func() any { return &callerFrame{} }),
		"Frames": stdlib.HostType("runtime.Frames", func() any { return &callerFrames{} }),
		"Func":   stdlib.HostType("runtime.Func", func() any { return &callerFunc{} }),
		"Callers": &runtime.BuiltinFunc{Name: "runtime.Callers", Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) < 2 {
				return nil, errors.New("runtime.Callers needs 2 args")
			}
			sl, ok := args[1].(*runtime.Slice)
			if !ok {
				return nil, fmt.Errorf("runtime.Callers: pc slice is %T", args[1])
			}
			// index 0 is the Callers builtin itself, like Go — CallerFrame
			// never resolves it. skip drops that many leading PCs.
			pcs := append([]uintptr{0}, vc.CallerPCs()...)
			skip := stdlib.IntOf(hostbridge.GoNative(args[0]))
			if skip > len(pcs) {
				skip = len(pcs)
			}
			pcs = pcs[skip:]
			n := len(pcs)
			if len(sl.Elems()) < n {
				n = len(sl.Elems())
			}
			for i := 0; i < n; i++ {
				sl.SetElem(int64(i), int64(pcs[i]))
			}
			return int64(n), nil
		}},
		"FuncForPC": &runtime.BuiltinFunc{Name: "runtime.FuncForPC", Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("runtime.FuncForPC needs 1 arg, got %d", len(args))
			}
			return &runtime.GoValue{V: funcForPC(vc, uintptr(stdlib.Int64Of(hostbridge.GoNative(args[0]))))}, nil
		}},
		"CallersFrames": &runtime.BuiltinFunc{Name: "runtime.CallersFrames", Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			sl, ok := args[0].(*runtime.Slice)
			if !ok {
				return nil, fmt.Errorf("runtime.CallersFrames: pcs is %T", args[0])
			}
			cf := &callerFrames{}
			for _, e := range sl.Elems() {
				pc := uintptr(stdlib.Int64Of(hostbridge.GoNative(e)))
				if s, ok := vc.CallerFrame(pc); ok {
					cf.sites = append(cf.sites, s)
					cf.pcs = append(cf.pcs, pc)
				}
			}
			return &runtime.GoValue{V: cf}, nil
		}},
	})
}

// callerFrames is the script-side *runtime.Frames: it iterates the
// call sites a runtime.Callers snapshot captured.
type callerFrames struct {
	sites []runtime.CallSite
	pcs   []uintptr // of each site
	i     int
}

// callerFrame is the script-side runtime.Frame.
type callerFrame struct {
	PC       uintptr
	Func     *callerFunc
	Function string
	File     string
	Line     int
	Entry    uintptr
}

// callerFunc is the script-side *runtime.Func.
type callerFunc struct {
	name  string
	file  string
	line  int
	entry uintptr
}

// The types that these stand for, which %T and package reflect show.
func (callerFrame) APIType() reflect.Type   { return reflect.TypeFor[goruntime.Frame]() }
func (*callerFrames) APIType() reflect.Type { return reflect.TypeFor[*goruntime.Frames]() }
func (*callerFunc) APIType() reflect.Type   { return reflect.TypeFor[*goruntime.Func]() }

// funcForPC finds the function at pc: a call site from Caller or Callers, a
// script function whose reflect.Value.Pointer is pc, or a host function.
// It returns nil when there is none.
func funcForPC(vc runtime.VMCaller, pc uintptr) *callerFunc {
	if s, ok := vc.CallerFrame(pc); ok {
		return &callerFunc{name: s.Name, file: s.File, line: s.Line, entry: pc}
	}
	if ref, ok := runtime.FuncAt(pc); ok {
		fn := ref.Fn
		if ref.Wrapper != "" {
			return &callerFunc{name: ref.Wrapper, file: "<autogenerated>", line: 1, entry: pc}
		}
		name := vm.FuncSymbol(fn)
		if ref.Bound {
			// go calls a method value through a wrapper of its own
			return &callerFunc{name: name + "-fm", file: "<autogenerated>", line: 1, entry: pc}
		}
		f := &callerFunc{name: name, entry: pc}
		if fn.Decl != nil && fn.Pkg != nil && fn.Pkg.Fset != nil {
			pos := fn.Pkg.Fset.Position(fn.Decl.Type.Pos())
			f.file, f.line = pos.Filename, pos.Line
		}
		return f
	}
	if f := goruntime.FuncForPC(pc); f != nil {
		file, line := f.FileLine(pc)
		return &callerFunc{name: f.Name(), file: file, line: line, entry: f.Entry()}
	}
	return nil
}

// Next implements (*runtime.Frames).Next — the bool reports whether a
// further call would yield another frame, so the last real frame
// returns false and `for { f, more := frames.Next(); ...; if !more {
// break } }` does not process an extra empty frame.
func (cf *callerFrames) Next() (callerFrame, bool) {
	if cf.i >= len(cf.sites) {
		return callerFrame{}, false
	}
	s, pc := cf.sites[cf.i], cf.pcs[cf.i]
	cf.i++
	return callerFrame{
		PC:       pc - 1, // go's too: in the call, not after it
		Func:     &callerFunc{name: s.Name},
		Function: s.Name,
		File:     s.File,
		Line:     s.Line,
	}, cf.i < len(cf.sites)
}

// Name implements (*runtime.Func).Name.
func (f *callerFunc) Name() string {
	if f == nil {
		return ""
	}
	return f.name
}

// FileLine implements (*runtime.Func).FileLine. The position is that of the
// PC the Func was made from, whatever pc is.
func (f *callerFunc) FileLine(pc uintptr) (file string, line int) {
	return f.file, f.line
}

// Entry implements (*runtime.Func).Entry.
func (f *callerFunc) Entry() uintptr { return f.entry }

// CleanupHandle is the runtime.Cleanup the bound AddCleanup returns:
// the interpreter has no GC to fire cleanups, so the handle is an
// inert token — Stop is a no-op.
type CleanupHandle struct{}

func (CleanupHandle) Stop() {}
