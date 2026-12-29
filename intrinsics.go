// Stdlib intrinsics: a small native surface bound into every engine so
// interpreted code doesn't have to parse GOROOT sources for the common
// cases. Script values are marshalled to Go natives at the boundary
// (hostbridge.GoNative) so the real fmt/strconv/... implementations do the work.
// Errors return Go-style (value, err) tuples where the real API has one.
//
// Deliberately small — anything absent falls through to lazy GOROOT source
// interpretation, which stays the documented path for full fidelity.

package minigo

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sync"

	"github.com/podhmo/minigo/internal/bind"
	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
	stdfmt "github.com/podhmo/minigo/internal/stdlib/fmt"
	stdio "github.com/podhmo/minigo/internal/stdlib/io"
	stdlibos "github.com/podhmo/minigo/internal/stdlib/os"
	stdtime "github.com/podhmo/minigo/internal/stdlib/time"
	"github.com/podhmo/minigo/internal/vm"
)

var ()

// hostType delegates to the shared binding machinery in internal/stdlib.
func hostType(name string, new func() any) *runtime.TypeDef {
	return stdlib.HostType(name, new)
}

// hostHelpers builds BuiltinFuncs whose Fn marshals arguments to Go natives
// and results back to runtime values.
type hostHelpers struct {
	env bind.Env // the narrow host-environment surface the bindings see
}

func (h *hostHelpers) Fn(name string, f func([]any) (any, error), target ...any) *runtime.BuiltinFunc {
	return h.Fnvc(name, func(_ runtime.VMCaller, a []any) (any, error) { return f(a) }, target...)
}

// argBufPool reuses the []any scratch that marshals script args for a
// host binding. The slice is dead when the binding's f returns — a
// binding may read elements and pass them (or subslices, as fmt's
// `a[1:]...` does) into synchronous calls but must not retain the
// slice itself; every binding here and under internal/stdlib honors
// that.
var argBufPool = sync.Pool{New: func() any {
	a := make([]any, 0, 8)
	return &a
}}

// hostArgs marshals args into a pooled []any; releaseHostArgs clears
// and returns the buffer.
func hostArgs(args []runtime.Value) ([]any, *[]any) {
	ap := argBufPool.Get().(*[]any)
	a := *ap
	if cap(a) < len(args) {
		a = make([]any, len(args))
	} else {
		a = a[:len(args)]
	}
	for i, v := range args {
		a[i] = hostbridge.GoNative(v)
	}
	return a, ap
}

func releaseHostArgs(a []any, ap *[]any) {
	clear(a[:cap(a)])
	*ap = a
	argBufPool.Put(ap)
}

// fnvc is fn for bindings that need the caller (e.g. deadlock-wait
// bookkeeping through the channel a host call hands to the script).
func (h *hostHelpers) Fnvc(name string, f func(runtime.VMCaller, []any) (any, error), target ...any) *runtime.BuiltinFunc {
	bf := &runtime.BuiltinFunc{Name: name, Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		a, ap := hostArgs(args)
		r, err := f(vc, a)
		releaseHostArgs(a, ap)
		if err != nil {
			return nil, err
		}
		return scriptVal(r), nil
	}}
	if len(target) > 0 {
		bf.Target = target[0]
	}
	return bf
}

// FnvcRaw is an arity-checked Fnvc, unless arity is negative, that also hands f the raw script
// args — an error argument must reach hostErrOf unflattened so a script
// error keeps its identity through the host (hostbridge.GoNative would format it).
func (h *hostHelpers) FnvcRaw(name string, arity int, f func(runtime.VMCaller, []any, []runtime.Value) (any, error), target ...any) *runtime.BuiltinFunc {
	bf := &runtime.BuiltinFunc{Name: name, Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if arity >= 0 && len(args) != arity {
			return nil, fmt.Errorf("%s needs %d args, got %d", name, arity, len(args))
		}
		a, ap := hostArgs(args)
		r, err := f(vc, a, args)
		releaseHostArgs(a, ap)
		if err != nil {
			return nil, err
		}
		return scriptVal(r), nil
	}}
	if len(target) > 0 {
		bf.Target = target[0]
	}
	return bf
}

// The exported variants satisfy stdlib.Helpers for the moved
// installers (P2-12c).
// Fn1/Fn2/Fn3 are arity-checked variants.
func (h *hostHelpers) Fn1(name string, f func([]any) (any, error), target ...any) *runtime.BuiltinFunc {
	return h.Arity(name, 1, f, target...)
}

func (h *hostHelpers) Fn2(name string, f func([]any) (any, error), target ...any) *runtime.BuiltinFunc {
	return h.Arity(name, 2, f, target...)
}

func (h *hostHelpers) Fn3(name string, f func([]any) (any, error), target ...any) *runtime.BuiltinFunc {
	return h.Arity(name, 3, f, target...)
}

func (h *hostHelpers) Arity(name string, n int, f func([]any) (any, error), target ...any) *runtime.BuiltinFunc {
	bf := &runtime.BuiltinFunc{Name: name, Fn: func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) < n {
			return nil, fmt.Errorf("%s needs %d args, got %d", name, n, len(args))
		}
		a, ap := hostArgs(args)
		r, err := f(a)
		releaseHostArgs(a, ap)
		if err != nil {
			return nil, err
		}
		return scriptVal(r), nil
	}}
	if len(target) > 0 {
		bf.Target = target[0]
	}
	return bf
}

// scriptVal delegates to the shared binding machinery in internal/stdlib.
func scriptVal(v any) runtime.Value {
	return stdlib.ScriptVal(v)
}

// timerChanBox/tickerChanBox/afterFuncTimer moved with the time
// installer (P2-12c); the aliases keep typeid_test.go's references.
type timerChanBox = stdtime.TimerChanBox
type afterFuncTimer = stdtime.AfterFuncTimer

// proxyHostType resolves the public spelling of a host type — the
// TypeAlias hook for the reflect facade (moved with the time
// installer, P2-12c).
func proxyHostType(rt reflect.Type) reflect.Type {
	return stdtime.ProxyHostType(rt)
}

// proxyUnwrapHost is the facade's UnwrapHost hook — the inverse of
// proxyHostType (P2-12c). A facade spelling UnwrapHost() answers the
// wrapped value itself (scriptFile, EngineStdout); the time boxes keep
// their package-level switch.
func proxyUnwrapHost(v any, t reflect.Type) (reflect.Value, bool) {
	if uw, ok := v.(interface{ UnwrapHost() any }); ok {
		if rv := reflect.ValueOf(uw.UnwrapHost()); rv.IsValid() && rv.Type().AssignableTo(t) {
			return rv, true
		}
	}
	return stdtime.ProxyUnwrapHost(v, t)
}

// asCell peels Named tags to reach the addressable cell underneath —
// the pointee slot whose Typ is the declared (static) type. Ref kinds
// (FieldRef/IndexRef) are not cells and report nil.

// ioAdapters bundles the env hooks the moved io package needs
// (P2-12): the declared method set and the fmt argument unwrap.
func (h *hostHelpers) ioAdapters() *stdio.Adapters {
	return &stdio.Adapters{
		MethodSetOf: func(v any) map[string]bool {
			set, _, _ := h.env.MethodSetOfValue(v)
			return set
		},
		UnwrapArg: stdfmt.UnwrapFmtArg,
		Live:      vm.LiveMember,
		Enter:     vm.EnterHostCall,
	}
}

func (h *hostHelpers) asReaderVM(vc runtime.MemberCaller, v any) (io.Reader, error) {
	return h.ioAdapters().AsReaderVM(vc, v)
}

func asWriterVM(vc runtime.MemberCaller, v any) (io.Writer, error) {
	return defaultIOAdapters.AsWriterVM(vc, v)
}

var defaultIOAdapters = &stdio.Adapters{UnwrapArg: stdfmt.UnwrapFmtArg, Live: vm.LiveMember, Enter: vm.EnterHostCall}

// out returns the environment's output writer (io.Discard when unset).
func (h *hostHelpers) out() io.Writer {
	if h.env == nil {
		return io.Discard
	}
	return h.env.Out()
}

// engineFileOf unwraps the script-visible os.Stdout facade to the real
// file for net's FileConn/FilePacketConn adapters (P2-12).
func engineFileOf(v any) *os.File {
	return stdlibos.EngineFileOf(v)
}

// cwdAbs anchors a script path at the virtual cwd without a roots check —
// for pure path math (filepath.Abs/Rel) where no filesystem is touched.
func (e *Engine) cwdAbs(p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(e.cwd, p)
}
