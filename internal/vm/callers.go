package vm

import (
	goruntime "runtime"
	"strings"
	"sync"

	"go/token"

	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/runtime"
)

// pcTable numbers the call sites that runtime.Callers and runtime.Caller
// reported. It is shared by all VMs: a PC that a package variable or
// another goroutine keeps has to name the same call everywhere, and the same
// call has the same PC each time, as in go.
var pcTable struct {
	sync.RWMutex
	index map[runtime.CallSite]int
	sites []runtime.CallSite
}

// pcStride is the distance between the PCs of two calls.
const pcStride = 16

// CallerPCs implements [runtime.VMCaller]. The PCs of go's own frames below
// the script are included, such as those of runtime.main. A caller that
// needs the sites only once uses CallSites.
//
// Like a go return address, a PC is just past its call: pc-1 is in the same
// call, and code that looks up pc-1 as go's documentation asks finds it. So
// is what is a few less, as go calls take several bytes.
func (v *VM) CallerPCs() []uintptr {
	sites, bottom := v.callSites()
	sites = append(sites, bottom...)
	pcs := make([]uintptr, len(sites))
	pcTable.Lock()
	defer pcTable.Unlock()
	if pcTable.index == nil {
		pcTable.index = map[runtime.CallSite]int{}
	}
	for i, s := range sites {
		n, ok := pcTable.index[s]
		if !ok {
			n = len(pcTable.sites)
			pcTable.index[s] = n
			pcTable.sites = append(pcTable.sites, s)
		}
		pcs[i] = uintptr(pcStride*(n+1) + pcStride/2)
	}
	return pcs
}

// CallerFrame implements [runtime.VMCaller].
func (v *VM) CallerFrame(pc uintptr) (runtime.CallSite, bool) {
	pcTable.RLock()
	defer pcTable.RUnlock()
	i := int(pc/pcStride) - 1
	if i < 0 || i >= len(pcTable.sites) {
		return runtime.CallSite{}, false
	}
	return pcTable.sites[i], true
}

// The frames of go's runtime below a script's, as this binary has them.
var mainCallSite, goexitCallSite, initCallSites = hostCallSites()

// hostCallSites reads the frames off the stack of a package initializer,
// which stands on those of all three.
func hostCallSites() (main, exit runtime.CallSite, init []runtime.CallSite) {
	main.Name, exit.Name = "runtime.main", "runtime.goexit"
	var pcs [32]uintptr
	frames := goruntime.CallersFrames(pcs[:goruntime.Callers(1, pcs[:])])
	for {
		f, more := frames.Next()
		site := runtime.CallSite{Name: f.Function, File: f.File, Line: f.Line}
		switch {
		case site.Name == main.Name:
			main = site
		case site.Name == exit.Name:
			exit = site
		}
		if strings.HasPrefix(site.Name, "runtime.") {
			init = append(init, site)
		}
		if !more {
			return main, exit, init
		}
	}
}

// stackRoot makes the frames from depth on a stack of their own, which
// starts in a call at site.
type stackRoot struct {
	depth int
	site  runtime.CallSite
}

// PushStackRoot implements [runtime.StackRooter].
func (v *VM) PushStackRoot(site runtime.CallSite) (pop func()) {
	n := len(v.roots)
	v.roots = append(v.roots, stackRoot{len(v.frames), site})
	return func() { v.roots = v.roots[:n] }
}

// CallSites implements [runtime.CallSiteLister]. Frames the in-flight panic
// already unwound appear where Go's traceback lists them: between the
// deferred-call chain and the still-live frames below.
func (v *VM) CallSites() []runtime.CallSite {
	sites, _ := v.callSites()
	return sites
}

// callSites is CallSites plus the frames of go's runtime that the stack
// stands on. A package initializer and a test start a stack of their own,
// whatever made the VM run them.
func (v *VM) callSites() (sites, bottom []runtime.CallSite) {
	root := 0
	switch {
	case len(v.roots) > 0:
		r := v.roots[len(v.roots)-1]
		root, bottom = r.depth, []runtime.CallSite{r.site, goexitCallSite}
	case v.task != nil:
		bottom = []runtime.CallSite{goexitCallSite}
	default:
		bottom = []runtime.CallSite{mainCallSite, goexitCallSite}
	}
	sites = make([]runtime.CallSite, 0, len(v.frames)+len(v.unwinding))
	inInit := false // the last site is a func init
	add := func(f *frame) (more bool) {
		if f.fn.PkgInit {
			if !inInit { // go's runtime calls a func init itself
				sites = append(sites, v.callSite(f))
			}
			bottom = initCallSites
			return false
		}
		sites = append(sites, v.callSite(f))
		inInit = isInitFunc(f.fn)
		return true
	}
	depth := len(v.frames)
	// unwinding stays populated through the drain even after the panic is
	// consumed, so the splice point is unwindDepth whenever it is non-empty.
	if len(v.unwinding) > 0 && v.unwindDepth < depth {
		depth = v.unwindDepth
	}
	for i := len(v.frames) - 1; i >= max(depth, root); i-- {
		if !add(v.frames[i]) {
			return sites, bottom
		}
	}
	// unwound frames list grouped by their panic, newest unwind first:
	// a superseding panic's frames precede the superseded panic's
	// leftovers, matching Go's per-panic traceback order. Groups are
	// keyed by panic and ordered by their last pop.
	seen := map[*runtime.Panic]bool{}
	for i := len(v.unwinding) - 1; i >= 0; i-- {
		pn := v.unwinding[i].pn
		if seen[pn] {
			continue
		}
		seen[pn] = true
		// a deferred call's caller is the unwinder itself — Go's stack
		// lists `runtime.gopanic` between the deferred chain and the
		// panicking frames, so runtime.Caller(2) inside a deferred
		// call resolves to the panicking frame (issue5856).
		sites = append(sites, gopanicCallSite)
		for _, e := range v.unwinding {
			if e.pn == pn && !add(e.f) {
				return sites, bottom
			}
		}
	}
	for i := depth - 1; i >= root; i-- {
		if !add(v.frames[i]) {
			break
		}
	}
	return sites, bottom
}

// callSite renders one frame for runtime.Callers: the function's Go
// symbol name and the source position it is (or was) executing.
func (v *VM) callSite(f *frame) runtime.CallSite {
	site := runtime.CallSite{Name: FuncSymbol(f.fn)}
	pos := f.callPos()
	if !pos.IsValid() && f.fn.Decl != nil {
		pos = f.fn.Decl.Pos()
	}
	if pos.IsValid() && f.fn.Pkg != nil && f.fn.Pkg.Fset != nil {
		p := f.fn.Pkg.Fset.Position(pos)
		site.File = p.Filename
		if site.File == "" {
			// a `//line :N` directive records no filename — gc renders
			// the unrecorded file as "??" in Frame.File.
			site.File = "??"
		}
		site.Line = p.Line
	}
	return site
}

// isInitFunc reports whether fn is a declared func init, which is compiled
// under the name init.N.
func isInitFunc(fn *runtime.Function) bool {
	return fn.Decl != nil && fn.Decl.Recv == nil && fn.Decl.Name != nil && fn.Decl.Name.Name == "init"
}

// callPos is the position go records for the call f is in, which is on the
// line of the opening parenthesis; a traceback points at the start of the
// expression instead.
func (f *frame) callPos() token.Pos {
	if f.ip > 0 {
		if ins := f.ch.Code[f.ip-1]; ins.Op == bytecode.OpCall && int(ins.C) < len(f.ch.CallSites) {
			if pos := f.ch.CallSites[ins.C].Pos; pos.IsValid() {
				return pos
			}
		}
	}
	return f.pos()
}
