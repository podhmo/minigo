// Package vm is the minigo stack-machine interpreter: it runs the
// [bytecode.Chunk] code produced by [github.com/podhmo/minigo/internal/compile].
//
// The host creates a [VM] with its [Hooks] filled in — the engine services
// the VM needs, such as builtins and lazy materialization of package
// members. [VM.Call] invokes a function-like value and is the error
// boundary: script panics and traps come back as errors. A *VM implements
// [runtime.VMCaller], through which host builtins call back into the script.
//
// Each Call runs inside a script process that the `go` statement's
// goroutines share. By default the outermost Call opens the process and
// ends it on return, stopping goroutines still running; to keep one
// process across several Calls, hold it with [VM.EnsureProc] instead.
//
// The process reports a deadlock when all its goroutines are parked with
// nothing left to wake them. Host intrinsics that will call into the
// script later, such as timers, must report the pending callback, or the
// waiting process may be reported as deadlocked.
package vm

import (
	"errors"
	"fmt"
	"go/token"
	"slices"

	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
)

// coerceVarPack converts the packed trailing arguments of a variadic
// call to the parameter's element type, like Go's implicit assignment
// of each argument to T: `f(1)` for `...float64` holds 1.0, `...uint8`
// truncates a non-constant shift `1<<n`, `...any` boxes 'a' as a rune.
// The pack is fresh (prepFrame built it), so converting in place is
// safe.
func (v *VM) coerceVarPack(f *frame, pack *runtime.Slice, td *runtime.TypeDef) {
	// few values change under the element conversion (varPackConverts), so
	// a pack of plain values (the common `f(x, y)`) skips the element-type
	// lookup entirely.
	first := -1
	for i, e := range pack.Elems() {
		if varPackConverts(e) {
			first = i
			break
		}
	}
	if first < 0 || v.H.ElemOf == nil {
		return
	}
	utd := v.peelNamed(td)
	if utd == nil || utd.Kind != runtime.KindSlice {
		return
	}
	et, err := v.H.ElemOf(utd)
	if err != nil || et == nil {
		return
	}
	// a basic element type takes an untyped constant straight from the
	// materialization memo coerceConcrete fills (`sum(i, 2, 3)` converts
	// the same chunk constants on every call).
	direct := et.Kind != runtime.KindInterface && et.Kind != runtime.KindAlias && et.HostNew == nil
	for i, e := range pack.Elems()[first:] {
		if u, ok := e.(*runtime.UConst); ok && direct {
			if r, hit := runtime.UConstMemo(u, et); hit {
				pack.SetElem(int64(first+i), r)
				continue
			}
		}
		if varPackConverts(e) {
			pack.SetElem(int64(first+i), v.coerce(f, e, et))
		}
	}
}

// varPackConverts reports whether a packed variadic argument still
// needs its element type: an untyped or typed constant, a nil, or a value
// of an unnamed type, which becomes a T of `...T` for a named T.
func varPackConverts(e runtime.Value) bool {
	if _, ok := constPayload(e); ok {
		return true
	}
	switch e := e.(type) {
	case runtime.Nil, *runtime.TypedNil,
		*runtime.Function, *runtime.Closure, *runtime.BoundMethod, *runtime.BuiltinFunc:
		return true
	case *runtime.Slice:
		return e.Typ == nil || e.Typ.Name == ""
	case *runtime.Map:
		return e.Typ == nil || e.Typ.Name == ""
	case *runtime.Chan:
		return e.Typ == nil || e.Typ.Name == ""
	}
	return false
}

// Call invokes a function-like value: [runtime.Function],
// [runtime.Closure], [runtime.BoundMethod], [runtime.BuiltinFunc],
// [runtime.TypeDef] (a conversion), or a [runtime.Cell] wrapping any of
// those. Script panics and traps are returned as errors. Unless a scope
// is held with [VM.EnsureProc], the outermost Call on a VM opens the
// script process and ends it on return.
func (v *VM) Call(callee runtime.Value, args []runtime.Value) (result runtime.Value, err error) {
	return v.callBounded(callee, args, nil, nil)
}

// callBounded is Call carrying the call site's spread element typedef
// into generic inference; nil spreadTd is an ordinary call.
func (v *VM) callBounded(callee runtime.Value, args []runtime.Value, statics []*runtime.TypeDef, spreadTd *runtime.TypeDef) (result runtime.Value, err error) {
	return v.callBoundedCatch(callee, args, statics, spreadTd, false)
}

// CallCatching is Call for a host callback whose host side recovers a
// panic of its own accord — text/template's safeCall around a FuncMap
// func. Called from a goroutine other than the VM's (an http handler
// executing a template), Call treats a panic in callee as a crash of the
// process; here it comes back as the returned error, for the host to
// re-raise where its recover is. The same holds on the VM's own goroutine
// when no script frame is below the call.
func (v *VM) CallCatching(callee runtime.Value, args []runtime.Value) (runtime.Value, error) {
	return v.callBoundedCatch(callee, args, nil, nil, true)
}

// callBoundedCatch is callBounded; catch returns a foreign goroutine's
// panic as the error instead of failing the process.
func (v *VM) callBoundedCatch(callee runtime.Value, args []runtime.Value, statics []*runtime.TypeDef, spreadTd *runtime.TypeDef, catch bool) (result runtime.Value, err error) {
	// goroutineID parses runtime.Stack, whose traceback walks the
	// interpreter's deep Go stack — tens of µs per call. Callbacks from
	// a SyncCallbacks builtin skip it through ownerCaller.
	gid := goroutineID()
	v.callMu.Lock()
	if v.tracebackMode == "" {
		v.tracebackMode = initialTracebackMode(v.H)
	}
	if v.callDepth > 0 && v.callGid != gid {
		v.callMu.Unlock()
		// a foreign goroutine — a retained host callback firing off-VM
		// (WaitGroup.Go, time.AfterFunc, a Pool.New hit from another
		// script goroutine): the owning goroutine holds this frame
		// stack, so run the call on a spawned child VM of the same
		// process and join it instead of racing the owner's frames.
		// a Call from a helper running one of this process's blocking
		// host calls is a synchronous re-entry — the host invoking a
		// script callback inside the call (sync.Once.Do's f). Its panic
		// propagates back through the join: the helper's recover hands
		// it to callReflectFunc, which re-panics it on the calling
		// goroutine where the script's own recover can see it. Failing
		// the process here would kill it before that recover runs.
		failProc := !catch
		if p := v.proc.Load(); p != nil && p.IsSyncCaller(gid) {
			failProc = false
		}
		t := v.spawn(callee, args, statics, spreadTd, failProc)
		werr := t.Wait()
		return t.Result, werr
	}
	v.callDepth++

	v.callGid = gid
	v.callMu.Unlock()
	return v.callEntered(callee, args, statics, spreadTd, catch)
}

// ownerCaller is the VMCaller a SyncCallbacks builtin receives: the
// builtin runs on the goroutine that owns the VM's in-flight Call and
// calls back before it returns, so a Call through it is a same-goroutine
// re-entry by construction and needs no goroutine id.
type ownerCaller struct{ *VM }

// bindProc keeps the owner binding: the embedded *VM's bindProc would
// rebind this caller to the VM's current proc, but an ownerCaller is
// already bound to its Call frame and must not pick up another proc.
func (o ownerCaller) bindProc() runtime.VMCaller { return o }

func (o ownerCaller) Call(callee runtime.Value, args []runtime.Value) (runtime.Value, error) {
	v := o.VM
	v.callMu.Lock()
	if v.callDepth == 0 {
		// no Call in flight to re-enter — take the general path.
		v.callMu.Unlock()
		return v.Call(callee, args)
	}
	v.callDepth++
	v.callMu.Unlock()
	return v.callEntered(callee, args, nil, nil, false)
}

// callEntered runs a Call whose callDepth increment is already done —
// callBounded's same-goroutine path — and undoes it on return. catch is
// CallCatching's.
func (v *VM) callEntered(callee runtime.Value, args []runtime.Value, statics []*runtime.TypeDef, spreadTd *runtime.TypeDef, catch bool) (result runtime.Value, err error) {
	defer func() {
		v.callMu.Lock()
		v.callDepth--
		if v.callDepth == 0 {
			v.callGid = 0
		}
		v.callMu.Unlock()
	}()
	if catch && !v.syncCall {
		v.syncCall = true
		defer func() { v.syncCall = false }()
	}
	if fn, ok := callee.(*runtime.Function); ok && fn.PkgInit {
		defer v.enterInit(fn)()
	}
	p := v.proc.Load()
	if p == nil {
		v.EnsureProc()
		defer v.ReleaseProc()
		p = v.proc.Load()
	}
	// register the calling goroutine for deadlock detection — released
	// when this Call's outermost frame returns.
	gid := v.callGid
	p.EnterG(gid)
	defer p.LeaveG(gid)
	defer func() {
		if r := recover(); r != nil {
			if ex, isExit := r.(*ExitRequest); isExit {
				p.Kill()
				result, err = nil, nil
				if ex.Code != 0 {
					err = ex
				}
			} else {
				result, err = nil, asError(r)
			}
		}
		// a goroutine's panic fails the process like Go's crash: report
		// the real failure over this call's own outcome (including a
		// procExit this goroutine received while unwinding)
		if ferr := p.FatalErr(); ferr != nil && (err == nil || IsProcExit(err)) {
			err = ferr
		}
	}()
	return v.call(callee, args, statics, spreadTd)
}

// call is Call without the boundary: script *Panic / *Trap propagate as Go
// panics through intermediate frames so defers and recover() see them.
// spreadTd carries the element typedef a trailing `xs...` slice supplied
// at the call site; nil when the call had no spread.
func (v *VM) call(callee runtime.Value, args []runtime.Value, statics []*runtime.TypeDef, spreadTd *runtime.TypeDef) (runtime.Value, error) {
	return v.callWindow(nil, callee, args, -1, nil, statics, spreadTd, nil)
}

// callHints is call for the OpCall site path (P4-4a): the per-arg
// static-typedef recipes ride along unresolved — generic inference
// asks for them lazily against the calling frame.
func (v *VM) callHints(f *frame, callee runtime.Value, args []runtime.Value, hints []bytecode.ArgHint, spreadTd *runtime.TypeDef, site *bytecode.CallSite) (runtime.Value, error) {
	return v.callWindow(f, callee, args, -1, hints, nil, spreadTd, site)
}

// callInPlace is call for an OpCall whose args stay on the operand
// stack: the caller dropped callee and statics and left its top argc
// operands, which become the callee's window — no argbuf copy. f is the
// calling frame — its argbuf backs any materialized args slice. The
// dispatch paths that need a real slice (linkname receiver prepend,
// builtin, conversion, host func) materialize it via inPlaceArgs.
func (v *VM) callInPlace(f *frame, callee runtime.Value, argc int, hints []bytecode.ArgHint, site *bytecode.CallSite) (runtime.Value, error) {
	return v.callWindow(f, callee, nil, argc, hints, nil, nil, site)
}

// inPlaceArgs materializes argc operands off the arena tail — the
// in-place call's args — when a dispatch arm needs a slice: they sit
// contiguously at the tail already, so the arena region IS the args
// slice. Nothing but this goroutine writes the tail during the call;
// builtins that keep their args take a private copy in callBuiltin
// like before.
func (v *VM) inPlaceArgs(f *frame, argc int, args []runtime.Value) []runtime.Value {
	if argc < 0 || args != nil {
		return args
	}
	return v.vals[len(v.vals)-argc:]
}

// resolveArgHints turns a call site's per-arg recipes into the
// static-typedef tier generic inference consumes — the lazy form of
// the operand ops argStatics used to emit (P4-4a). cf is the CALLING
// frame: locals, upvals and package globals read its cells.
func (v *VM) resolveArgHints(cf *frame, hints []bytecode.ArgHint) []*runtime.TypeDef {
	consts := cf.ch.Consts
	statics := make([]*runtime.TypeDef, len(hints))
	for i, h := range hints {
		switch h.Kind {
		case bytecode.HintTyp:
			if td, ok := consts[h.A].(*runtime.TypeDef); ok {
				statics[i] = td
			}
		case bytecode.HintLocalTyp:
			statics[i] = cf.localTyp(int(h.A))
		case bytecode.HintUpvalTyp:
			if h.A >= 0 && int(h.A) < len(cf.upvals) {
				statics[i] = cf.upvals[h.A].Typ
			}
		case bytecode.HintGlobalTyp:
			if old, ok := cf.fn.Pkg.Globals.Get(consts[h.A].(string)); ok {
				if c, isCell := old.(*runtime.Cell); isCell {
					statics[i] = c.DeclaredTyp()
				}
			}
		case bytecode.HintDeferredTyp:
			site := cf.ch.CallSites[h.A]
			td, err := v.deferredType(cf, site)
			if err != nil {
				panic(trapErr(site.Pos, err))
			}
			// the operand path ran OpLocalType after every compiled
			// type expression — a resolved local decl needs the same
			// outer-args wrap or its identity loses the instantiation.
			if td != nil {
				td = v.outerTypedef(cf, td)
			}
			statics[i] = td
		case bytecode.HintDeferredValueTyp:
			site := cf.ch.CallSites[h.A]
			td, _, err := v.deferredValueTyp(cf, site)
			if err != nil {
				panic(trapErr(site.Pos, err))
			}
			statics[i] = td
		}
	}
	return statics
}

func (v *VM) callWindow(f *frame, callee runtime.Value, args []runtime.Value, winArgs int, hints []bytecode.ArgHint, statics []*runtime.TypeDef, spreadTd *runtime.TypeDef, site *bytecode.CallSite) (runtime.Value, error) {
	if p := v.proc.Load(); p != nil {
		select {
		case <-p.Done():
			// the process ended while this call was queued — a sibling
			// panic already won; die like Go's exit() rather than
			// running the call's observable effects.
			panic(procExit{})
		default:
		}
	}
	var seen map[*runtime.Function]bool
	for {
		// a bodiless decl may carry //go:linkname wiring it to another
		// package's implementation — resolve before dispatch so a
		// builtin or typedef target sees the generic callee path.
		if fn := linknameDecl(callee); fn != nil && v.H.Linkname != nil {
			tv, ok, err := v.H.Linkname(v, fn)
			if err != nil {
				return nil, err
			}
			if ok && !seen[fn] {
				if seen == nil {
					seen = map[*runtime.Function]bool{}
				}
				seen[fn] = true
				args = v.inPlaceArgs(f, winArgs, args)
				// materialized — the args no longer sit in the arena window.
				winArgs = -1
				callee, args = relinkCallee(callee, tv, args)
				continue
			}
		}
		switch c := callee.(type) {
		case *runtime.BuiltinFunc:
			return v.callBuiltin(c, v.inPlaceArgs(f, winArgs, args))
		case *runtime.TypeDef:
			args = v.inPlaceArgs(f, winArgs, args)
			if len(args) != 1 {
				return nil, fmt.Errorf("conversion to %s needs exactly one argument", c.Name)
			}
			if _, isTuple := args[0].(*runtime.Tuple); isTuple {
				// a lone `A(f())` arg's spread arm lets a result tuple
				// reach the conversion — gc rejects multi-value args
				// to conversions too (`A(pair())`).
				return nil, fmt.Errorf("multiple-value call in single-value context")
			}
			var srcTd *runtime.TypeDef
			if len(statics) == 1 {
				srcTd = statics[0]
			} else if len(hints) == 1 {
				if st := v.resolveArgHints(f, hints); len(st) == 1 {
					srcTd = st[0]
				}
			}
			return v.convertFrom(c, args[0], srcTd)
		case runtime.Nil, *runtime.TypedNil, *runtime.IfaceNil:
			// calling a nil function value panics like a nil deref in Go
			panic(runtime.NilDerefPanic())
		case *runtime.Named:
			// a value of a named func type calls through its underlying
			callee = runtime.Unwrap(callee)
			continue
		case *runtime.GoValue:
			if fv := hostbridge.RVOf(c.V); fv.IsValid() && fv.Kind() == hostbridge.KindFunc {
				name := fmt.Sprintf("%v", fv.Type())
				iargs := v.inPlaceArgs(f, winArgs, args)
				if err := spreadArityErr(fv.Type(), iargs, name); err != nil {
					return nil, err
				}
				margs, err := v.matBuiltinArgs(expandSpread(iargs), c.V, false)
				if err != nil {
					return nil, fmt.Errorf("%s %w", name, err)
				}
				return callReflectFunc(name, fv, v, ownArrays(margs))
			}
			return nil, fmt.Errorf("value of type %T is not callable", callee)
		default:
			if dv, ok := runtime.Deref(callee); ok {
				callee = dv
				continue
			}
		}
		break
	}
	fr, err := v.prepFrameSeen(f, callee, args, winArgs, hints, statics, spreadTd, site, seen)
	if err != nil {
		return nil, err
	}
	v.exec(fr)
	var r runtime.Value = runtime.NIL
	if fr.sp > 0 {
		r = fr.stack[fr.sp-1]
	}
	freeFrame(fr)
	return r, nil
}

// callBuiltin runs a builtin. It lives outside call's callee switch so
// the panic-annotating defer open-codes: inside the for {} it allocated
// a heap closure on every builtin call.
func (v *VM) callBuiltin(c *runtime.BuiltinFunc, args []runtime.Value) (runtime.Value, error) {
	if c.Target != nil {
		if ft := hostbridge.TypeOf(c.Target); ft != nil && ft.Kind() == hostbridge.KindFunc {
			if err := spreadArityErr(ft, args, c.Name); err != nil {
				return nil, err
			}
		}
	}
	if !c.Forwards {
		args = expandSpread(args)
	}
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		r = asScriptPanic(r)
		// a builtin has no frame of its own — record one attributed
		// to the OpCall site so its failure names the builtin.
		if c.Name != "" {
			var entry string
			var info runtime.TracebackFrame
			if n := len(v.frames); n > 0 {
				caller := v.frames[n-1]
				entry = v.frameLine(caller, caller.pos(), c.Name+"() (builtin)", true)
				info = traceFrameInfo(caller)
			} else {
				entry = c.Name + "() (builtin)"
			}
			addTraceFrame(r, entry, info, v.tracebackMode)
		}
		panic(r)
	}()
	if runtime.BuiltinOwner(c) != nil {
		// a package-bound host call sees materialized constants —
		// interpreter builtins (Pkg nil) get UConst so their own
		// constant arms keep working (append's element-type
		// conversion, real/imag's constant domain).
		var err error
		if args, err = v.matBuiltinArgs(args, c.Target, c.KeepConstArgs); err != nil {
			return nil, fmt.Errorf("%s %w", c.Name, err)
		}
	} else if c.Target != nil {
		// a bound host method carries no Pkg — its args marshal raw,
		// but gc's assignability rules still apply.
		if err := v.boundArgsCheck(args, c.Target); err != nil {
			return nil, fmt.Errorf("%s %w", c.Name, err)
		}
	}
	// args on an in-place call are a view into the arena — either the
	// caller window's tail (inPlaceArgs) or the operand stack slice
	// the len/cap fast path passes. A builtin that calls back into
	// script can reach a yield whose suspended-frame park truncates
	// that region and lets the loop body's pushes overwrite it
	// (driveFuncIter); a retaining builtin keeps it past the call —
	// task.F binds it into a taskCall — while the next OpCall rewrites
	// the same slots. Both get a private copy like popArgs' buffer
	// always produced. A leaf builtin does none of those, so it reads
	// the window in place.
	if !c.Leaf {
		if n := len(args); n > 0 && len(v.vals) >= n && &args[0] == &v.vals[len(v.vals)-n] {
			args = append([]runtime.Value{}, args...)
		} else if c.RetainsArgs {
			args = append([]runtime.Value{}, args...)
		}
	}
	if slices.ContainsFunc(args, holdsArray) && !v.predeclared(c) {
		// the host may keep an argument (context.WithValue, errors.Join).
		args = ownArrays(args)
	}
	var vc runtime.VMCaller = ownerCaller{v}
	if !c.SyncCallbacks {
		vc = bindCaller(v)
	}
	r, err := c.Fn(vc, args)
	if err != nil {
		repanic(err)
	}
	return r, err
}

// repanic raises err again when it is the panic of a function that the script
// passed to a builtin: the call returned it as an error, and the panic goes
// through the builtin in Go.
func repanic(err error) {
	var p *runtime.Panic
	if errors.As(err, &p) {
		panic(p)
	}
}

// predeclared reports whether c is one of the language's own builtins
// (len, append), which keep no argument uncopied.
func (v *VM) predeclared(c *runtime.BuiltinFunc) bool {
	if runtime.BuiltinOwner(c) != nil || c.Target != nil || v.H.Builtin == nil {
		return false
	}
	b, ok := v.H.Builtin(c.Name)
	return ok && b == runtime.Value(c)
}

// linknameDecl returns the bodiless *runtime.Function behind a callable —
// a Function itself, a Closure's Fn, or a BoundMethod's Fn — or nil when
// the callee has a body to run.
func linknameDecl(callee runtime.Value) *runtime.Function {
	var fn *runtime.Function
	switch c := callee.(type) {
	case *runtime.Function:
		fn = c
	case *runtime.Closure:
		fn = c.Fn
	case *runtime.BoundMethod:
		fn = c.Fn
	}
	if fn == nil || fn.Decl == nil || fn.Decl.Body != nil {
		return nil
	}
	return fn
}

// relinkCallee substitutes the linkname-resolved target for callee,
// keeping a bound method's receiver: a resolved Function is called as a
// method of the original receiver, while a non-function target (a
// builtin, a host func) takes the receiver as its first argument — the
// call sequence gc emits for a linked method.
func relinkCallee(callee, tv runtime.Value, args []runtime.Value) (runtime.Value, []runtime.Value) {
	bm, ok := callee.(*runtime.BoundMethod)
	if !ok {
		return tv, args
	}
	if tfn, ok := tv.(*runtime.Function); ok {
		return &runtime.BoundMethod{Recv: bm.Recv, Fn: tfn}, args
	}
	return tv, append([]runtime.Value{bm.Recv}, args...)
}

// prepFrameSeen is prepFrame carrying the linkname resolutions already
// followed for this call — a pull decl whose pushed symbol resolves to
// itself (or a longer cycle) would otherwise re-dispatch forever.
func (v *VM) prepFrameSeen(cf *frame, callee runtime.Value, args []runtime.Value, winArgs int, hints []bytecode.ArgHint, statics []*runtime.TypeDef, spreadTd *runtime.TypeDef, site *bytecode.CallSite, seen map[*runtime.Function]bool) (*frame, error) {
	// an in-place call reads its args off the arena tail — the view is
	// aliased, never written, so inference and the BoundMethod arm see
	// them without a copy.
	if winArgs >= 0 && args == nil {
		args = v.vals[len(v.vals)-winArgs:]
	}
	var fn *runtime.Function
	var upvals []*runtime.Cell
	switch c := callee.(type) {
	case *runtime.Function:
		fn = c
	case *runtime.Closure:
		fn = c.Fn
		upvals = c.Upvals
	case *runtime.BoundMethod:
		fn = c.Fn
		if !fn.PtrRecv {
			recv := c.Recv
			direct, directNil := recv.(*runtime.DirectNilReceiver)
			if directNil {
				recv = direct.Value
			}
			if tn, isNil := asTypedNil(recv); isNil && tn.Typ != nil && tn.Typ.Kind == runtime.KindPointer {
				if directNil {
					// a callee-position bind dispatches the *T→T
					// wrapper directly: gc reports a nil
					// dereference, not the checked-wrapper text.
					panic(runtime.NilDerefPanic())
				}
				// an interface-boxed nil binds the receiver lazily; the
				// implicit *T→T method wrapper panics when the call
				// actually runs.
				qual := ""
				if fn.Pkg != nil && fn.Pkg.Name != "" {
					qual = fn.Pkg.Name + "."
				}
				panic(runtime.PlainPanic(fmt.Sprintf("value method %s%s called using nil *%s pointer", qual, fn.Name, fn.Recv)))
			}
		}
		if winArgs >= 0 {
			// in-place args live in the arena — shift the window one
			// slot right so the receiver can take its head.
			base := len(v.vals) - winArgs
			v.vals = append(v.vals, nil)
			copy(v.vals[base+1:], v.vals[base:len(v.vals)-1])
			v.vals[base] = c.Recv
			winArgs++
			args = v.vals[len(v.vals)-winArgs:]
		} else {
			// prepend into the VM scratch: the slice is consumed by
			// arg binding below — no per-call alloc. Init code that
			// may run between here and binding can issue bound-method
			// spread calls on this VM, so the pending args lift off
			// the scratch at the EnsureReadyRun site.
			v.recvBuf = append(v.recvBuf[:0], c.Recv)
			v.recvBuf = append(v.recvBuf, args...)
			args = v.recvBuf
		}
	default:
		return nil, fmt.Errorf("value of type %T is not callable", callee)
	}
	// a bodiless declaration may carry a //go:linkname directive whose
	// target argument wires it to a real implementation in another
	// package — substitute the resolved target and re-dispatch.
	if fn != nil && fn.Decl != nil && fn.Decl.Body == nil {
		if v.H.Linkname != nil {
			tv, ok, err := v.H.Linkname(v, fn)
			if err != nil {
				return nil, err
			}
			if ok && !seen[fn] {
				if seen == nil {
					seen = map[*runtime.Function]bool{}
				}
				seen[fn] = true
				return v.prepFrameSeen(cf, tv, args, winArgs, hints, statics, spreadTd, site, seen)
			}
		}
		// An unresolved bodiless decl compiles to a zero-return shim,
		// which is only acceptable for the standard library's result-free no-op class
		// (registration hooks and memory primitives an interpreter
		// needn't run). A decl with results would silently answer
		// wrong — runtime_rand replying 0 looped maphash.MakeSeed —
		// so trap instead of running the shim. So would dropping a
		// function it takes: synctest.Run(f) has to run f.
		if !skippableShim(fn) {
			where := ""
			if fn.Pkg != nil && fn.Pkg.Fset != nil {
				where = fmt.Sprintf(" declared at %s", fn.Pkg.Fset.Position(fn.Decl.Pos()))
			}
			name := fn.Name
			if fn.Pkg != nil && fn.Pkg.Name != "" {
				name = fn.Pkg.Name + "." + name
			}
			return nil, fmt.Errorf("no implementation for bodiless decl %s%s", name, where)
		}
	}
	// generic function called without instantiation (Id(40)): infer the
	// unbound type arguments from the runtime argument types. A method of
	// an instantiated generic type arrives partly bound — the receiver's
	// own type binds stay, only the method's own type params infer.
	if fn != nil && len(fn.TParams) > 0 && hasUnbound(fn.TParams, fn.Binds) {
		if statics == nil && len(hints) > 0 {
			// P4-4a: resolve the arg-hint recipes only now that
			// inference actually asks — against the CALLING frame's
			// locals, upvals and globals.
			statics = v.resolveArgHints(cf, hints)
		}
		expanded := expandSpread(args)
		matched := false
		if site != nil {
			if gs, ok := site.Cache.Load().(*genCallSlot); ok &&
				gs.match(v, fn, expanded, statics, spreadTd) {
				fn = gs.inst
				matched = true
			}
		}
		if !matched {
			inferred, err := v.inferCached(fn, expanded, statics, spreadTd)
			if err != nil {
				return nil, err
			}
			if site != nil {
				if gs := newGenCallSlot(v, fn, inferred, expanded, statics, spreadTd); gs != nil {
					site.Cache.Store(gs)
				}
			}
			fn = inferred
		}
		if site != nil && site.KeepFn {
			cf.keepOperand(site, fn, "") // the result types need the inferred binds
		}
	}
	// a method call is a value touch of the method's declaring package:
	// under GoCompatibleInit its vars and init() must have run before
	// the body executes. Method calls reach code the member query never
	// touched — embed.FS.Open reads dotFile, and an init() writing into
	// an import expects the import live (go/parser→scannerhooks). A
	// package another goroutine initializes is waited for; its own
	// initializer keeps running, so an init cycle cannot deadlock.
	//
	// Plain functions were initialized through the member touch that served
	// them. When their package is still being initialized, and likewise when
	// its own code calls a method, the initializer handed this goroutine the
	// function that runs: the call is then part of the initializer.
	if p := fn.Pkg; v.needsReady(p) {
		_, isMethod := callee.(*runtime.BoundMethod)
		isMethod = isMethod || fn.Recv != ""
		own := cf != nil && cf.fn.Pkg == p
		if cf != nil && (own || !isMethod) && p.State() == runtime.Initializing {
			v.joinInit(p)
		} else if isMethod {
			if len(args) > 0 && len(v.recvBuf) > 0 && &args[0] == &v.recvBuf[0] {
				// init runs on this VM and may issue its own bound-method
				// spread calls — lift the pending args off the shared
				// scratch before it can be overwritten.
				args = append([]runtime.Value(nil), args...)
			}
			// Go runs a package only after its imports are initialized: one
			// that imports p cannot have got the value from p's initializer.
			handed := cf == nil || cf.fn.Pkg == nil || !runtime.Imports(cf.fn.Pkg, p)
			if err := v.ensureReadyFor(p, handed); err != nil {
				return nil, err
			}
		}
	}
	if err := runtime.EnsureCompiled(fn); err != nil {
		// attribute the failure to the callee: name its declaration so the
		// trap (recorded at the caller's OpCall site) still says where the
		// uncompilable function lives.
		where := ""
		if fn.Decl != nil && fn.Pkg != nil && fn.Pkg.Fset != nil {
			where = fmt.Sprintf(" declared at %s", fn.Pkg.Fset.Position(fn.Decl.Pos()))
		}
		return nil, fmt.Errorf("compile %s%s: %w", fn.Name, where, err)
	}
	if len(v.frames) >= maxFrames {
		return nil, fmt.Errorf("stack exhausted: frame limit %d", maxFrames)
	}
	ch := runtime.ConcreteChunk(fn.Chunk)
	nCells := ch.NLocals
	fr := frameForChunk(ch)
	fr.fn, fr.ch, fr.upvals = fn, ch, upvals
	// The window starts at the arena's live top: for a nested call
	// that is the caller's operand end; for a root call the arena is
	// reset. Dead tails from unwound frames are already reclaimed by
	// the unwinding frame's own stack reset, so nothing trims here —
	// trimming to a suspended top frame's end would wrongly cut into
	// the running frame's operands during a parked yield body.
	fr.v = v
	if len(v.frames) == 0 {
		v.vals = v.vals[:0]
	}
	if winArgs >= 0 {
		// an in-place call: the caller's top winArgs operands are the
		// arguments — the window covers them, no copy. Binding reads
		// them off the window and empties it afterward.
		fr.base = len(v.vals) - winArgs
		fr.sp = winArgs
		args = v.vals[fr.base:]
	} else {
		fr.base = len(v.vals)
		fr.sp = 0
	}
	fr.stack = v.vals[fr.base:]
	fr.valsCap = cap(v.vals)
	// locals is a value array: only slots the compiler marked boxed
	// (P4-2a) — or every slot on an unclassified chunk — get a cell;
	// plain slots hold their value in place and allocate nothing.
	// Boxed cells come out of one block — a cell per local was the
	// interpreter's largest allocation source (a frame per call,
	// NLocals+2 objects each); addressability is unchanged since
	// locals[i] may still be replaced or captured. Every chunk lays
	// the pooled block out one cell per slot: boxed slots start on
	// theirs, and a plain slot promoted by a ref takes cells[i] — no
	// allocation per promotion. Whether the chunk can leak is decided
	// per call, not statically: a pooled cell that actually publishes
	// flags the frame cellsLeaked and freeFrame drops the block like
	// cellsShared, so frames that only carry ref-bearing code they
	// never execute still recycle. chunkCellsEscape feeds only the
	// spike metric now.
	chunkCellsEscape(ch)
	var cells []runtime.Cell
	if nCells > 0 {
		if cap(fr.cells) < nCells {
			fr.cells = make([]runtime.Cell, nCells)
			v.profAllocs++
		}
		cells = fr.cells[:nCells]
		fr.cellsAligned = true
	}
	if cap(fr.locals) < ch.NLocals {
		fr.locals = make([]runtime.Value, ch.NLocals)
		v.profAllocs++
	} else {
		fr.locals = fr.locals[:ch.NLocals]
	}
	if cap(fr.ltyps) < ch.NLocals {
		fr.ltyps = make([]*runtime.TypeDef, ch.NLocals)
		v.profAllocs++
	} else {
		fr.ltyps = fr.ltyps[:ch.NLocals]
	}
	if cap(fr.slotRefs) < nCells {
		fr.slotRefs = make([]localCell, nCells)
		v.profAllocs++
	}
	refs := fr.slotRefs[:nCells]
	published := ch.PublishedSlots.Load()
	for i := 0; i < ch.NLocals; i++ {
		learned := i < 64 && published&(uint64(1)<<uint(i)) != 0
		if learned || ch.Boxed == nil || (i < len(ch.Boxed) && ch.Boxed[i]) {
			if learned {
				// This slot published its cell in an earlier call. Give it
				// its own heap cell from the start so publishing it does not
				// force the frame's whole pooled block to be dropped.
				refs[i].c = &runtime.Cell{Elem: runtime.NIL}
				v.profAllocs++
			} else {
				cells[i].Elem = runtime.NIL
				refs[i].c = &cells[i]
			}
			fr.locals[i] = &refs[i]
		} else {
			fr.locals[i] = runtime.NIL
		}
	}
	// bind params; arity mismatches are compile errors in Go, so trap
	n := ch.NParams
	want := n
	if ch.IsVararg {
		want = n - 1 // the last slot collects the rest; zero extras is fine
	}
	if !ch.IsVararg && len(args) > 0 {
		if _, ok := args[len(args)-1].(*runtime.Spread); ok {
			return nil, fmt.Errorf("cannot use ... in call to non-variadic %s", fn.Name)
		}
	}
	if len(args) < want {
		return nil, fmt.Errorf("not enough arguments to %s: %d given, want %d", fn.Name, len(args), want)
	}
	if ch.IsVararg && len(args) < n && len(args) > 0 {
		// the trailing `xs...` marker must land on the variadic slot:
		// `f(xs...)` on `func f(x any, ys ...int)` leaves x unbound —
		// gc's "not enough arguments in call to f".
		if _, ok := args[len(args)-1].(*runtime.Spread); ok {
			return nil, fmt.Errorf("not enough arguments in call to %s", fn.Name)
		}
	}
	if !ch.IsVararg && len(args) > n {
		return nil, fmt.Errorf("too many arguments to %s: %d given, want %d", fn.Name, len(args), n)
	}
	for i := 0; i < n; i++ {
		var a runtime.Value = runtime.NIL
		if i < len(args) {
			a = args[i]
		}
		if ch.IsVararg && i == n-1 {
			rest := runtime.NIL
			if i < len(args) {
				if sp, ok := args[len(args)-1].(*runtime.Spread); ok {
					// `f(xs...)` binds the variadic parameter to the
					// passed slice itself (Go's no-copy special case);
					// extras in front of the spread are a compile
					// error in gc (`too many arguments in call`).
					if len(args) > i+1 {
						return nil, fmt.Errorf("too many arguments in call to %s", fn.Name)
					}
					// sharing the *Slice is safe because slice
					// headers are never mutated in place: a
					// callee's `xs = append(xs, …)` or `xs =
					// xs[1:]` stores a fresh header in its own
					// cell, while element writes reach the
					// shared backing array as in Go.
					rest = sp.S
					if sp.Nil {
						// a nil slice binds the parameter to
						// nil, not to an empty slice.
						rest = runtime.NIL
					}
				} else {
					pack := runtime.NewSlice(append([]runtime.Value{}, args[i:]...), nil)
					fr.vpack = pack
					rest = pack
				}
			}
			fr.putLocal(i, rest)
			break
		}
		fr.putLocal(i, valueCopy(a))
	}
	if len(v.recvBuf) > 0 {
		// a receiver prepend's args are bound into locals (or the
		// vararg pack) — drop the references so the scratch doesn't
		// pin the last call's arguments until the next prepend.
		clear(v.recvBuf[:cap(v.recvBuf)])
		v.recvBuf = v.recvBuf[:0]
	}
	if winArgs >= 0 {
		// params consumed — nil the arg slots (their values now live
		// in locals) so the arena's dead region pins nothing, and
		// empty the window for the first op.
		clear(fr.stack[:winArgs])
		fr.sp = 0
		fr.stack = fr.stack[:0]
	}
	if v.H.Prof != nil {
		// exact per-function call counts — counted once the call is
		// committed: arity or binding errors above must not tally a
		// function that never ran.
		v.H.Prof.countCall(fn, ch)
	}
	return fr, nil
}

// spreadArityErr enforces gc's `xs...` arity rules where the callee's
// signature is known: a spread never targets a non-variadic callee, and
// nothing may sit between the fixed params and the spread — `f(p, xs...)`
// is legal, `f(p, extra, xs...)` is `too many arguments in call to f`.
func spreadArityErr(ft hostbridge.Type, args []runtime.Value, name string) error {
	if len(args) == 0 {
		return nil
	}
	if _, ok := args[len(args)-1].(*runtime.Spread); !ok {
		return nil
	}
	if !ft.IsVariadic() {
		return fmt.Errorf("cannot use ... in call to non-variadic %s", name)
	}
	if fixed := ft.NumIn() - 1; len(args)-1 > fixed {
		return fmt.Errorf("too many arguments in call to %s", name)
	}
	return nil
}

// expandSpread replaces a trailing `xs...` marker over a real slice with
// one argument per element, for callees that take a flat argument list
// (builtins, host funcs, generic inference). A virtual slice's marker
// stays: append and variadic binding expand it lazily, and every other
// callee fails on it rather than answering wrong.
func expandSpread(args []runtime.Value) []runtime.Value {
	n := len(args)
	if n == 0 {
		return args
	}
	sp, ok := args[n-1].(*runtime.Spread)
	if !ok || sp.S.Virtual() {
		return args
	}
	out := make([]runtime.Value, 0, n-1+len(sp.S.Elems()))
	out = append(out, args[:n-1]...)
	return append(out, sp.S.Elems()...)
}

func firstArg(args []runtime.Value) runtime.Value {
	if len(args) == 0 {
		return runtime.NIL
	}
	return args[0]
}

// popArgsCallSite pops argc args off the stack for a call op whose
// arg metadata lives on the call site's ArgHint record (P4-4): no
// static-typedef operands exist, and the returned hint slice drops
// the spread source's static like popArgsBuf dropped its tail.
// Deferred and spawned calls take the same path — their args must
// not alias caller scratch, so the buffer is allocated per call.
//
// mode is the call op's B flag: 1 expands a trailing slice/string
// spread (`f(xs...)`) and reports the spread slice's element typedef
// so a generic callee can still infer `Sum(n...)`'s T=int off a nil
// []int; 2 spreads a lone call argument's result tuple (`f(g())` —
// the only multi-value spread Go allows).
func (v *VM) popArgsCallSite(f *frame, argc int, mode int, pos token.Pos, site *bytecode.CallSite) ([]runtime.Value, []bytecode.ArgHint, *runtime.TypeDef) {
	args, spreadTd := v.popArgsBuf(f, argc, mode, pos, make([]runtime.Value, argc))
	if argc > 0 { // a length-0 slice allocates no backing array
		v.profAllocs++
	}
	hints := site.Args
	if mode == 1 && len(hints) >= argc {
		hints = hints[:argc-1]
	}
	return args, hints, spreadTd
}

// popLaterCall pops the callee and args of a defer or go statement, whose
// call runs after this frame has moved on.
func (v *VM) popLaterCall(f *frame, ins bytecode.Instruction) (runtime.Value, []runtime.Value, callTyps) {
	args, hints, spreadTd := v.popArgsCallSite(f, int(ins.A), int(ins.B), ins.Pos, f.ch.CallSites[ins.C])
	args = ownArrays(args)
	fn := f.pop()
	typs := callTyps{spreadTd: spreadTd}
	if len(hints) > 0 {
		typs.statics = v.resolveArgHints(f, hints)
	}
	return fn, args, typs
}

// popArgsBuf pops into the caller-provided buffer (sized at least
// argc): the spread modes may still reassign args to a longer or
// foreign slice.
func (v *VM) popArgsBuf(f *frame, argc int, mode int, pos token.Pos, args []runtime.Value) ([]runtime.Value, *runtime.TypeDef) {
	for i := argc - 1; i >= 0; i-- {
		args[i] = f.pop()
	}
	// a lone call argument spreads its result tuple into the callee's
	// params — `swap(swap(a, b))` — the only multi-value spread Go
	// allows; any other single value stays one argument.
	if mode == 2 && argc == 1 {
		if t, ok := args[0].(*runtime.Tuple); ok {
			args = t.Elems
		}
		// the lone static describes the call expression's declared result;
		// a tuple expansion past position 0 leaves it unused (staticAt
		// bounds-checks), and a single result — `f(error(e))` — keeps it.
		return args, nil
	}
	// args stay lazy across the boundary: the callee's declared-param
	// coerce applies Go's constant-to-type conversion (`f('a')` into an
	// int param), and host marshaling materializes what is left.
	if mode == 1 {
		if argc == 0 {
			f.trap("spread call with no arguments")
		}
		last := args[argc-1]
		var declared *runtime.TypeDef
		if dv, ok := runtime.Deref(last); ok {
			last = dv
		}
		if sv, ok := UnboxHostSlice(last); ok {
			// a boxed host slice (net.IP) spreads as its elements; the
			// callee sees a copy, not the host backing
			last = sv
		}
		if in, ok := last.(*runtime.IfaceNil); ok {
			last = &runtime.TypedNil{Typ: in.Typ}
		}
		if tn, ok := last.(*runtime.TypedNil); ok {
			if runtime.NilKind(tn.Typ) != runtime.KindSlice {
				f.trap("cannot use nil %s as spread argument", tdName(tn.Typ))
			}
			declared = tn.Typ
			// keep the spread marker: a nil slice expands to zero args
			// but the call's arity rules still apply — `sum(5, xs...)`
			// on a nil xs is gc's "too many arguments", and a
			// non-variadic callee never accepts the spread at all.
			args[argc-1] = &runtime.Spread{S: &runtime.Slice{Typ: declared}, Nil: true}
			return args, v.elemTypedef(f, declared)
		}
		var namedTyp *runtime.TypeDef
		if n, ok := last.(*runtime.Named); ok {
			namedTyp = n.Typ
			last = n.V
		}
		// a declared untyped const keeps its UConst box past the call
		// boundary — `const s = "ab"; append(b, s...)` spreads like
		// the literal, so materialize before the string check.
		last = v.materialize(f, last)
		str, isString := last.(string)
		if !isString {
			// a bound named string (html/template.HTML) keeps its raw host
			// scalar as the Named payload; Go's string spread assignability
			// covers it too.
			if rv := hostbridge.RVOf(last); rv.IsValid() && rv.Kind() == hostbridge.KindString {
				str, isString = rv.String(), true
			}
		}
		if isString {
			// append([]byte, s...) spreads the string's bytes — the
			// only legal string spread in Go. Carry it as the Spread
			// marker (like a slice spread) so a Forwards callee such as
			// append counts it as a spread for gc's growth rule, not
			// as individual element args.
			args = args[:argc-1]
			args = append(args, &runtime.Spread{S: runtime.NewByteSlice([]byte(str), nil)})
			return args, nil
		}
		if _, isNil := last.(runtime.Nil); isNil {
			args = args[:argc-1]
			return args, nil
		}
		if last == nil || last == runtime.NIL {
			// f(nil...) on a nil slice expands to zero arguments
			args = args[:argc-1]
			return args, nil
		}
		s, ok := last.(*runtime.Slice)
		if !ok {
			f.trap("cannot use %T as spread argument", last)
		}
		declared = s.Typ
		// the slice rides to the callee whole: a script variadic
		// parameter binds to it directly (Go passes the slice itself,
		// so element writes and in-capacity appends reach the
		// caller), and callees without a bytecode frame expand it
		// through expandSpread.
		args[argc-1] = &runtime.Spread{S: s}
		spreadTd := v.elemTypedef(f, declared)
		if spreadTd == nil && namedTyp != nil {
			spreadTd = v.elemTypedef(f, namedTyp)
		}
		return args, spreadTd
	}
	return args, nil
}
