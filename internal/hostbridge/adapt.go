// adapt.go wraps script callables and values for host func/interface
// parameters: AdaptFuncWith runs script functions back on the calling
// VM through reflect.MakeFunc, adaptIface boxes struct-shaped values in
// the scriptIface/scriptFS proxies from iface.go, and
// funcMapPanicValue maps a FuncMap func's script panic to its payload.
package hostbridge

import (
	"errors"
	"fmt"
	"go/ast"
	"reflect"

	"github.com/podhmo/minigo/internal/runtime"
)

// FuncMapGuard converts a FuncMap func's arguments on the calling VM.
// vm's *funcMapSig implements it; nil disables the FuncMap path.
type FuncMapGuard interface {
	Guard(callee runtime.Value) runtime.Value
}

// adaptIface reports a scriptIface-family proxy for v when v declares
// every method interface t requires. Pure reflect cannot fabricate
// interface impls, so the adapter's static method set must contain t's
// — and the proxy variant is picked by whether the script declares the
// OPTIONAL-probe methods (io.WriterTo/io.ReaderFrom, asserted by
// io.Copy and friends): a Read-only script value adapted to io.Reader
// must NOT satisfy WriterTo, or io.Copy calls a method that does not
// exist and returns its error instead of copying through Read.
func (m *Marshal) adaptIface(v runtime.Value, t reflect.Type, vc runtime.MemberCaller) (reflect.Value, bool) {
	if vc == nil {
		return reflect.Value{}, false
	}
	// script containers only — a struct value or a pointer box (cell,
	// field/index ref) or named tag carrying one. The IfaceMember probes
	// below apply the receiver rule to whatever box arrived.
	switch v.(type) {
	case *runtime.Struct, *runtime.Named,
		*runtime.Cell, *runtime.FieldRef, *runtime.IndexRef:
	default:
		return reflect.Value{}, false
	}
	if t == contextType {
		if c, ok := ScriptContext(vc, m.AnchorMember, v); ok {
			out := reflect.New(t).Elem()
			out.Set(reflect.ValueOf(c))
			return out, true
		}
		return reflect.Value{}, false
	}
	// v is the arg as passed — a bare *Struct or a pointer box wrapping
	// it. Go stores the pointer when the caller passes &s, so the
	// adapter's declared surface must come from that box's method set.
	si := &scriptIface{vc: vc, recv: v, m: m}
	// the probe answers "does the arg offer this method" — the value's
	// method set under Go's receiver rule, so a bare struct no longer
	// advertises a WriteTo it could never satisfy.
	hasWT := runtime.HasIfaceMethod(vc, v, "WriteTo")
	hasRF := runtime.HasIfaceMethod(vc, v, "ReadFrom")
	var proxy any = si
	switch {
	case hasWT && hasRF:
		proxy = scriptIfaceWTRF{si}
	case hasWT:
		proxy = scriptIfaceWT{si}
	case hasRF:
		proxy = scriptIfaceRF{si}
	}
	st := reflect.TypeOf(proxy)
	if !st.Implements(t) {
		// the fs.FS family sits beside the io surface above: a script
		// value declaring Open — an interpreted embed.FS, or a script
		// type with an Open method — adapts through scriptFS. It is
		// probed only when the io proxy cannot serve t, so a script
		// io.Reader keeps the honest WriteTo/ReadFrom surface.
		if fsv := m.scriptFSFor(vc, v); fsv != nil && reflect.TypeOf(fsv).Implements(t) {
			proxy = fsv
			st = reflect.TypeOf(proxy)
		}
		if !st.Implements(t) {
			// fs.File beside it: a script value declaring Stat — an
			// embed openFile, a script file type, or a file a host
			// handed back — adapts through the same per-file probe
			// Open results get.
			if fv := m.scriptFileFor(vc, v); fv != nil && reflect.TypeOf(fv).Implements(t) {
				proxy = fv
				st = reflect.TypeOf(proxy)
			}
		}
		if !st.Implements(t) {
			if sv := scriptSourceProxy(vc, v, m); reflect.TypeOf(sv).Implements(t) {
				proxy = sv
				st = reflect.TypeOf(proxy)
			}
		}
	}
	if !st.Implements(t) {
		return reflect.Value{}, false
	}
	for i := 0; i < t.NumMethod(); i++ {
		if !runtime.HasIfaceMethod(vc, v, t.Method(i).Name) {
			return reflect.Value{}, false
		}
	}
	out := reflect.New(t).Elem()
	out.Set(reflect.ValueOf(proxy))
	return out, true
}

// scriptSource is the narrow host proxy for math/rand's Source family.
// Unlike scriptIface it exposes only the methods being adapted, so host
// code cannot discover a Seed or Uint64 method the script never declared
// through an opportunistic type assertion.
type scriptSource struct {
	core *scriptIface
}

type scriptSource64 struct {
	*scriptSource
}

func scriptSourceProxy(vc runtime.MemberCaller, recv runtime.Value, m *Marshal) any {
	base := &scriptSource{core: &scriptIface{vc: vc, recv: recv, m: m}}
	if runtime.HasIfaceMethod(vc, recv, "Uint64") {
		return &scriptSource64{scriptSource: base}
	}
	return base
}

func (s *scriptSource) ScriptValue() runtime.Value { return s.core.recv }

func (s *scriptSource) Int63() int64 {
	rs := s.core.mustCall("Int63")
	return intOut(rs, 0)
}

func (s *scriptSource) Seed(seed int64) {
	s.core.mustCall("Seed", seed)
}

func (s *scriptSource64) Uint64() uint64 {
	rs := s.core.mustCall("Uint64")
	return uintScalar(rs, 0)
}

// funcMapPanicValue maps the error a script FuncMap func came back with
// to the value the host panics with. text/template recovers that panic
// in safeCall — an error stands as is, anything else prints with %v —
// so a script panic must cross as its payload: panic("boom") reads
// `error calling p: boom`, not the `panic: boom` the *runtime.Panic
// renders. Other failures (a trap, a mismatched argument) keep their
// error.
func (m *Marshal) funcMapPanicValue(err error, vc runtime.VMCaller) any {
	var p *runtime.Panic
	if !errors.As(err, &p) || p == nil {
		return err
	}
	switch x := p.Value.(type) {
	case *runtime.GoValue:
		return x.V
	case *runtime.Named:
		if gv, ok := x.V.(*runtime.GoValue); ok {
			return gv.V
		}
	}
	if _, ok := runtime.IfaceMember(vc, p.Value, "Error"); ok {
		if e := m.hostErr(vc, p.Value); e != nil {
			return e
		}
	}
	if s, ok := runtime.IfaceCallString(vc, p.Value, "String"); ok {
		return s
	}
	hv := m.DeepHost(p.Value, vc, m.NewWalk())
	// a plain script struct VALUE deep-hosts to a *projection pointer;
	// the script panicked with the struct, not a pointer to it — hand
	// the host the pointee so template's %v reads `{x}` like gc, not
	// `&{x}`. Only a *runtime.Struct payload qualifies: a panic with
	// `&S{}` arrives as *runtime.Cell and keeps its `&` form. Keep
	// the pointer too when it carries error/Stringer — the method
	// set lives on it (e.g. a boundsError projection's Error).
	// the payload may carry a declared-type tag — peel it for the
	// shape check; *runtime.Cell (a `&S{}` panic) stays wrapped and
	// keeps the `&` form.
	if _, isStruct := runtime.Unwrap(p.Value).(*runtime.Struct); isStruct {
		if rv := reflect.ValueOf(hv); rv.IsValid() &&
			rv.Kind() == reflect.Pointer && rv.Elem().Kind() == reflect.Struct {
			if _, isErr := hv.(error); !isErr {
				if _, isStr := hv.(fmt.Stringer); !isStr {
					return rv.Elem().Interface()
				}
			}
		}
	}
	return hv
}

// SigHostType builds a host func type for a script signature: each
// predeclared basic and `error` keeps its Go type, everything else is
// `any`. A trailing ...T parameter stays variadic.
func SigHostType(sig *ast.FuncType) Type {
	slot := func(e ast.Expr) Type {
		if id, ok := e.(*ast.Ident); ok {
			if id.Name == "error" {
				return ErrorType
			}
			if rt := HostBasicTypes[id.Name]; rt != nil {
				return rt
			}
		}
		return anyType
	}
	var in, out []Type
	variadic := false
	if sig.Params != nil {
		for _, fl := range sig.Params.List {
			e := fl.Type
			var rt Type
			if el, ok := e.(*ast.Ellipsis); ok {
				variadic = true
				rt = SliceOf(slot(el.Elt))
			} else {
				rt = slot(e)
			}
			for range max(1, len(fl.Names)) {
				in = append(in, rt)
			}
		}
	}
	if sig.Results != nil {
		for _, fl := range sig.Results.List {
			for range max(1, len(fl.Names)) {
				out = append(out, slot(fl.Type))
			}
		}
	}
	return FuncOf(in, out, variadic)
}

// adaptFunc wraps a script callable as a host-typed func so methods taking
// a func parameter (sync.Once.Do, sort callbacks, WalkDir-style visitors)
// can invoke it: calls run back on vc — the VM the host call is executing
// on, which is the right goroutine for synchronous host callbacks. A host
// that retains the func and calls it later from another goroutine
// (sync.WaitGroup.Go, time.AfterFunc) lands on vc.Call from a foreign
// goroutine, which reroutes to a spawned child VM — see Call.
func (m *Marshal) adaptFunc(x runtime.Value, t reflect.Type, vc runtime.VMCaller) (reflect.Value, error) {
	return m.adaptFuncOut(x, t, vc, false)
}

// adaptFuncOut is adaptFunc; opaque hands a result to an `any` result
// slot as is rather than marshaling it (see hostFieldValue).
func (m *Marshal) adaptFuncOut(x runtime.Value, t reflect.Type, vc runtime.VMCaller, opaque bool) (reflect.Value, error) {
	return m.AdaptFuncWith(x, t, vc, AdaptOpts{Opaque: opaque})
}

// adaptOpts tunes adaptFuncWith beyond adaptFunc's defaults.
type AdaptOpts struct {
	// Opaque hands a result to an `any` result slot as is (see
	// adaptFuncOut).
	Opaque bool
	// FuncMap marks a func registered through template.FuncMap: its
	// arguments convert to the declared script types, and a script
	// panic reaches the host as its payload (see funcMapPanicValue).
	FuncMap FuncMapGuard
}

// adaptFuncWith is adaptFuncOut with the full option set.
func (m *Marshal) AdaptFuncWith(x runtime.Value, t reflect.Type, vc runtime.VMCaller, o AdaptOpts) (reflect.Value, error) {
	opaque := o.Opaque
	if vc == nil {
		return reflect.Value{}, fmt.Errorf("cannot adapt %T to %s off-VM", x, t)
	}
	switch x.(type) {
	case *runtime.Function, *runtime.Closure, *runtime.BoundMethod, *runtime.BuiltinFunc, *runtime.Named:
	default:
		return reflect.Value{}, fmt.Errorf("cannot use %T as %s", x, t)
	}
	fv := reflect.MakeFunc(t, func(in []reflect.Value) []reflect.Value {
		vc := m.AnchorCaller(m.liveCaller(vc))
		callee, call := x, vc.Call
		if o.FuncMap != nil {
			callee = o.FuncMap.Guard(x)
			if cc, ok := vc.(runtime.CatchCaller); ok {
				call = cc.CallCatching
			}
		}
		sargs := make([]runtime.Value, 0, len(in))
		for i, a := range in {
			if t.IsVariadic() && i == len(in)-1 {
				// the host packs a ...T call into one slice; the script
				// callee collects separate args back into its own ...T.
				for j := range a.Len() {
					e := a.Index(j)
					if pe := m.projectedVal(e); pe != nil {
						m.pullProjected(pe, vc, map[runtime.Value]bool{})
						sargs = append(sargs, pe.sv)
						continue
					}
					sargs = append(sargs, GoSlotValueOf(e))
				}
				continue
			}
			if pe := m.projectedVal(a); pe != nil {
				// the arg is a host projection a call on this
				// goroutine made of a script container — the FuncMap
				// param reads the script value (typedef + methods),
				// not the method-less projected map/slice.
				m.pullProjected(pe, vc, map[runtime.Value]bool{})
				sargs = append(sargs, pe.sv)
				continue
			}
			sargs = append(sargs, GoSlotValueOf(a))
		}
		r, err := call(callee, sargs)
		if err != nil {
			if o.FuncMap != nil {
				panic(m.funcMapPanicValue(err, vc))
			}
			panic(err)
		}
		// mirror the callee's writes into the host projections the
		// caller still reads — all of them, not just resolved args:
		// a no-arg func mutating a captured map has no resolved arg
		// to push through.
		m.syncRegistered(vc)
		nout := t.NumOut()
		var rs []runtime.Value
		if tup, ok := r.(*runtime.Tuple); ok {
			rs = tup.Elems
		} else {
			rs = []runtime.Value{r}
		}
		out := make([]reflect.Value, nout)
		for i := range out {
			var rv reflect.Value
			var err error
			if opaque && i < len(rs) && t.Out(i) == anyType {
				// the pool stores the result verbatim, exactly as Put
				// does: marshaling would lose the script type of a
				// named non-struct (slog's `(*buffer.Buffer)(&b)`
				// reading back as *[]uint8) and run a struct's
				// niladic methods via its host projection.
				rv, err = OpaqueStoreArg("*sync.Pool", "Put", 0, rs[i], m.Materialize)
			} else if i < len(rs) {
				rv, err = m.ToReflect(rs[i], t.Out(i), vc)
			} else {
				rv, err = m.ToReflect(runtime.NIL, t.Out(i), vc)
			}
			if err != nil {
				panic(err)
			}
			out[i] = rv
		}
		return out
	})
	return fv, nil
}
