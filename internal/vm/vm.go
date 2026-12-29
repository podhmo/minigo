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
	"fmt"
	"go/ast"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/process"
	"github.com/podhmo/minigo/internal/runtime"
)

// VM is a stack machine. Create one as a struct literal with [Hooks] set
// in H, then run code with [VM.Call].
//
// Each VM is confined to one goroutine; the `go` statement forks a fresh
// VM sharing the same process so goroutines genuinely interleave on host
// goroutines. Only package state (globals, the materialization cache,
// channels) is shared between them. A Call from another goroutine — a
// host-retained callback firing off-VM (WaitGroup.Go, time.AfterFunc) — is
// safe: it runs on a child VM of the same process.
type VM struct {
	// intKinds caches intKindOf; nextIntKind is the entry to replace next.
	intKinds    [4]intKind
	nextIntKind int
	// switching is the OpSwitch whose cases are being tested, if any.
	switching switching

	H Hooks

	// ifaceMemo memoizes interface satisfaction for this VM (one per
	// goroutine, so unshared); ifaceEpoch is the method-set epoch it
	// was filled under.
	ifaceMemo  map[ifaceKey]bool
	ifaceEpoch uint64

	// keyCtx is the scratch resolve ctx for instTypeKey's constraint
	// lookups — a TypeDef is ~1 KB, so the specialization key reuses
	// this one instead of minting a throwaway per instantiate.
	keyCtx *runtime.TypeDef

	// recvBuf is the scratch arg slice for a BoundMethod's receiver
	// prepend: the prepended args are consumed by arg binding inside
	// the same prepFrameSeen — cleared after binding — and lifted to
	// a fresh slice when init code that could write the buffer runs
	// in between (a package's first method call on this VM).
	recvBuf []runtime.Value

	// unsafePtrMint is the no-proc fallback for the uintptr-mint table
	// (mintUnsafePtr) — live VMs record on the shared process table so
	// a pointer minted on one goroutine revives on a sibling.
	unsafePtrMint map[uint64]*mintEnt

	// hostTds holds the named host types hostTypedefOf is walking the
	// element of.
	hostTds map[hostbridge.Type]*runtime.TypeDef
	// hostIfaces memoizes hostIfaceTyp.
	hostIfaces map[hostbridge.Type]*runtime.TypeDef

	// frames is the live call stack (innermost last); recover() consults it.
	frames []*frame
	// vals is the goroutine's contiguous operand stack: each frame's
	// operand region is the window vals[f.base : f.base+f.sp], ordered
	// by call. Its length tracks the innermost live frame's top; a
	// suspended frame's window may sit beyond it while a yield body
	// parks the tail (see driveFuncIter).
	vals []runtime.Value
	// profTick is the Profiler tick this VM last checked in at.
	profTick uint64
	// profAllocs counts the interpreter allocations this VM made since
	// its last safepoint; profCheck flushes it to the Profiler.
	profAllocs int64
	// profBodies are the range-over-func bodies running now, outermost
	// first. profMovedAt is the lowest frame that one has moved and left
	// since the Profiler last walked the stack, if profMoved.
	profBodies  []profBody
	profMovedAt int
	profMoved   bool
	// callMu guards callDepth/callGid: the goroutine id owning the
	// in-flight Call(s). A foreign goroutine's Call spawns instead.
	callMu    sync.Mutex
	callDepth int
	callGid   int64
	// inflight is the script panic currently being propagated, visible to
	// recover() only while a frame's defers are running.
	inflight *runtime.Panic
	// unwindDepth is the frame-stack index where the inflight panic's
	// deferred-call chain roots — the gopanic position in Go's terms.
	// recover() counts real frames pushed at or above it: exactly one
	// means legal. Meaningful only while inflight is non-nil.
	unwindDepth int
	// unwinding lists frames popped by panics, each tagged with the
	// panic that unwound it — kept so runtime.Callers still sees the
	// panicking frames while defers run, like Go's traceback does. A
	// consumed panic's entries are dropped at the transition: Go lists
	// no unwound frames for a dead unwind.
	unwinding []unwoundFrame
	// consumedPanic records the panic recover() just consumed, so
	// unwind can drop its unwound frames even when a superseding panic
	// was in flight (the consumed one differs from the frame's own).
	consumedPanic *runtime.Panic
	// draining counts unwind loops currently running a frame's defers.
	// While one is live a panic unwinding a deferred call has not
	// reached its process boundary yet — the owner still has defers
	// to run — so failProc holds off even though the popped owner no
	// longer counts in len(v.frames).
	draining int
	// roots are the stack roots of the tests running on this VM.
	roots []stackRoot

	// srcCache maps filename -> source lines for traceback snippets;
	// populated lazily and only on the error path.
	srcCache map[string][]string
	// tracebackMode is captured when the first Call on this process VM
	// starts, so a script cannot change it by mutating the host environment.
	tracebackMode runtime.TracebackMode

	// proc is the process this VM belongs to: every goroutine spawned by
	// `go` shares it. The outermost Call owns it; when that Call returns,
	// done closes and every parked channel op aborts with procExit (like
	// a Go process exiting under live goroutines). A goroutine's panic
	// fails the process the same way, aborting everyone else.
	// Written under callMu, but read without it — a host callback on a
	// foreign goroutine (context.AfterFunc, an http handler) checks it
	// while the owner's ReleaseProc clears it — so it is atomic; read it
	// once into a local for a check-then-use.
	proc      atomic.Pointer[process.Proc]
	procHolds int
	// procBinding is the last processCaller bindProc minted for this VM.
	// It is immutable, so a hot builtin loop can reuse it while process
	// and initializer scope stay unchanged.
	procBinding      runtime.VMCaller
	procBindingProc  *process.Proc
	procBindingScope *runtime.InitScope
	// procDead records that this VM's process ended — a dead process
	// spawns nothing, so a timer or host callback bound to a finished
	// run never starts on a detached process.
	procDead bool
	// initScope is the package initializers this VM's code is part of. The
	// owner sets it around an initializer; a foreign callback reads it.
	initScope atomic.Pointer[runtime.InitScope]
	task      *runtime.Task // this VM's own spawn handle; nil on the root
	// syncCall marks a VM spawned for a synchronous re-entry — a
	// callback the host invokes inside a blocking host call
	// (sync.Once.Do's f) reaching Call from the helper goroutine. Its
	// panic propagates back through the joining Call instead of
	// failing the process the way a real goroutine's would.
	syncCall bool

	// lenB/capB cache the predeclared len/cap builtins for
	// OpLenCallFold's identity probe — resolved lazily on the first
	// fold, since a bare VM's Hooks may carry no Builtin lookup.
	lenB, capB runtime.Value
	lenCapDone bool
}

// assignCell stores into a cell, coercing to the cell's declared type
// first when one was stamped by a `var x T` / `x := T(v)` / typed-param
// coerce. `x = v` then enforces the same assignability as `var x T = v`,
// and a named basic type keeps its tag across plain assignment.
func (v *VM) assignCell(f *frame, c *runtime.Cell, val runtime.Value) {
	c.Prepare()
	if c.ReadOnly {
		f.trap("cannot assign to constant")
	}
	val = v.retypeStore(f, c.Elem, c.Typ, val)
	c.MarkStore()
	if !v.overwriteArray(c, val) {
		c.Elem = valueCopy(val)
	}
}

// assignLocal stores into local slot i: a boxed slot goes through
// assignCell; a plain slot applies the same store rules against the
// slot's own value and declared typedef (ltyps), with the array
// in-place overwrite preserved so slice views of `x` keep reading the
// updated backing.
func (v *VM) assignLocal(f *frame, i int, val runtime.Value) {
	if c, ok := f.boxedCell(i); ok {
		v.assignCell(f, c, val)
		return
	}
	val = v.retypeStore(f, f.locals[i], f.localTyp(i), val)
	if !v.overwriteInPlace(f.localTyp(i), f.locals[i], val) {
		f.locals[i] = valueCopy(val)
	}
}

// retypeStore computes the value a store into a slot currently holding
// oldElem with declared typedef typ should record — assignCell's
// assignability rules, shared by the boxed and plain-slot paths.
func (v *VM) retypeStore(f *frame, oldElem runtime.Value, typ *runtime.TypeDef, val runtime.Value) runtime.Value {
	if typ != nil {
		return v.coerce(f, val, typ)
	}
	if _, isConst := constPayload(val); !isConst && sameBareScalar(oldElem, val) {
		// a bare scalar into a slot holding the same bare kind: re-typing
		// is the identity — skip the builtin typedef lookup and the UConst
		// round trip on the hot `x = x + 1` path.
		return val
	}
	// an unstamped slot's declared type is the tag its initial value
	// carried — `x := int8(1)` leaves Named{int8} in the slot, and a
	// later `x = v` enforces the same assignability. Bare values
	// answer through their dynamic type.
	var ct *runtime.TypeDef
	if en, ok := oldElem.(*runtime.Named); ok && en.Typ != nil {
		ct = en.Typ
	} else {
		ct = v.typeOfValue(oldElem)
	}
	if vn, ok := val.(*runtime.Named); ok && vn.Typ != nil && ct != nil &&
		vn.Typ.Name != "" && ct.Name != "" && ct.Kind != runtime.KindInterface &&
		!v.sameTypeDef(vn.Typ, ct) {
		f.trap("cannot use value (type %s) as %s in assignment", spelledTyp(vn.Typ), spelledTyp(ct))
	}
	if u, isConst := constPayload(val); isConst {
		// a constant bound into a variable takes the variable's
		// type — `d := Second; d = 5` stays a Duration.
		if ct != nil {
			return v.materializeConst(f, u, ct)
		}
		return v.materialize(f, val)
	}
	if u2, isScalar := bareScalarConst(val); isScalar && ct != nil {
		// `x = 300` re-types into the slot's tag — an out-of-range
		// literal traps like gc's compile-time overflow error.
		return v.materializeConst(f, u2, ct)
	}
	if _, isNil := val.(runtime.Nil); isNil {
		// `p = nil` keeps the variable's inferred type — a *T var
		// holds a nil *T, not an untyped nil (Go's zero is typed).
		// The nil keeps the tag so member selects and comparisons
		// still resolve on it.
		if pt := v.pointeeTag(oldElem); pt != nil {
			return &runtime.TypedNil{Typ: &runtime.TypeDef{Kind: runtime.KindPointer, Elem: pt}}
		}
		if tag := containerTyp(oldElem); tag != nil && v.nilableTypedef(tag) {
			return &runtime.TypedNil{Typ: tag}
		}
	}
	return val
}

// checkAddrBase panics like Go when the address-of target's base is a
// nil pointer (invalid memory address) or a nil slice (index out of
// range — key renders the failed index).
func (v *VM) checkAddrBase(base, key runtime.Value) {
	tn, isNil := asTypedNil(base)
	if !isNil {
		return
	}
	switch v.peelNamed(tn.Typ).Kind {
	case runtime.KindPointer:
		panic(runtime.NilDerefPanic())
	case runtime.KindSlice:
		panic(runtime.BoundsPanic(runtime.Unwrap(key), 0))
	}
}

// checkIndexRefBounds enforces `&s[i]`'s bounds at the address-of: the
// ref defers element access to its first use, but Go panics where the
// index expression evaluates — and rejects `&str[i]` outright, strings
// being unaddressable. A non-int key is left to the first use.
func (v *VM) checkIndexRefBounds(f *frame, base, key runtime.Value) {
	n := -1
	switch b := runtime.Unwrap(base).(type) {
	case *runtime.Slice:
		n = int(b.Len())
	case string:
		f.trap("cannot take the address of string element")
	case *runtime.GoValue:
		rv := hostbridge.RVOf(b.V)
		switch rv.Kind() {
		case hostbridge.KindSlice, hostbridge.KindArray:
			n = rv.Len()
		case hostbridge.KindString:
			f.trap("cannot take the address of string element")
		}
	}
	if n < 0 {
		return
	}
	if i, ok := hostbridge.IndexSmallInt(key); ok && (i < 0 || i >= int64(n)) {
		panic(runtime.BoundsPanic(i, n))
	}
}

// assignRef stores a value into a resolved assignment target — the
// phase-2 store of OpSetRefs. The ref carries the target's storage
// shape: IndexRef/FieldRef go through the typed index/field stores so
// element typedefs still coerce; a bare Cell is a variable or pointer
// cell; a Named pointer unwraps in setIndirect.
func (v *VM) assignRef(f *frame, ref, val runtime.Value) {
	switch r := ref.(type) {
	case *runtime.IndexRef:
		v.setIndex(f, r.Base, r.Key, val)
		return
	case *runtime.FieldRef:
		if st, idx, ok := pointedField(f, r); ok {
			v.storeField(f, st, idx, val)
			return
		}
		v.setField(f, r.Base, r.Name, val)
		return
	case *runtime.Cell:
		r.Prepare()
		if !r.ReadOnly && v.overwriteArray(r, val) {
			return
		}
		v.assignCell(f, r, val)
		return
	case *runtime.DerefRef:
		loc, ok := runtime.Deref(r.Ptr)
		if !ok {
			// `*m[k].p = v`: the pointer field read crosses the map
			// element's copy — resolve it like an interior write.
			loc, ok = v.refThrough(f, r.Ptr)
		}
		if !ok {
			f.trap("deref of non-pointer %T", r.Ptr)
			return
		}
		if in, ok := r.Ptr.(*runtime.DerefRef); ok {
			// `**vp = x`: the pointer *vp has the type vp was converted to
			if p, ok := runtime.Deref(in.Ptr); ok {
				if n, ok := p.(*runtime.Named); ok && n.Typ != nil && n.Typ.Kind == runtime.KindPointer {
					loc = v.readConverted(f, n.Typ, loc)
				}
			}
		}
		// `*p = T{...}` overwrites the pointee struct in place (see
		// overwriteStruct) so implicit-&v receivers keep the store.
		if c, isCell := loc.(*runtime.Cell); isCell && !c.ReadOnly {
			cv := val
			if c.Typ != nil {
				cv = v.coerce(f, val, c.Typ)
			}
			if v.overwriteStruct(c, cv) {
				return
			}
		}
		v.assignRef(f, loc, val)
		return
	case runtime.Nil:
		return // `_` — the value is discarded
	}
	v.setIndirect(f, ref, val)
}

// setIndirect stores through a pointer-like ref — the OpSetInd body
// (`*p = v`) and the pointer-shaped targets of OpSetRefs.
func (v *VM) setIndirect(f *frame, ref, val runtime.Value) {
	if tn, ok := asTypedNil(ref); ok && tn.Typ.Kind == runtime.KindPointer {
		panic(runtime.NilDerefPanic())
	}
	// a Named pointer unwraps to its cell so the pointee's
	// declared type still constrains the store (`*p = v` on a
	// `var p P` where P is `type P *Sq`, or `*s = v` through a
	// `(*stringValue)(p)` view). The pointer's element typedef
	// wins over the cell's own tag: the cell may be shared with a
	// differently-typed alias (`*string` vs `*stringValue`), and
	// the stored value un-wraps so the other view keeps its tag.
	ur := ref
	var ptrTd *runtime.TypeDef
	for {
		n, isNamed := ur.(*runtime.Named)
		if !isNamed {
			break
		}
		if n.Typ != nil && n.Typ.Kind == runtime.KindPointer {
			ptrTd = n.Typ
		}
		ur = n.V
	}
	if np, ok := runtime.NumberPtrOf(ur); ok {
		np.Store(v.coerce(f, val, np.Typ()))
		return
	}
	if c, ok := ur.(*runtime.Cell); ok {
		c.Prepare()
		if c.ReadOnly {
			f.trap("cannot assign to constant")
		}
		if ptrTd != nil {
			// A converted pointer only re-views the storage — the cell
			// keeps its own declared tag, so `*(*uint)(&w) = 7` leaves
			// `var w W` a W (its method set still resolves) instead of
			// a bare uint. An inferred cell takes the tag its current
			// value carries; an untagged one keeps the bare store.
			storageTd := c.Typ
			if storageTd == nil {
				if en, ok := c.Elem.(*runtime.Named); ok && tagIsNamed(en.Typ) {
					storageTd = en.Typ
				}
			}
			val = v.convertedPtrStore(f, ptrTd, val, storageTd)
			if storageTd == nil {
				if sv, ok := runtime.LikeNamedScalar(c.Elem, val); ok {
					val = sv // the variable stays a time.Duration
				}
			}
		} else if c.Typ != nil {
			val = v.coerce(f, val, c.Typ)
		}
	}
	if fr, ok := ur.(*runtime.FieldRef); ok && ptrTd != nil {
		// A field is already typed by its declaring struct, unlike an
		// inferred cell: writing through a converted pointer re-views the
		// storage for this store only, then the field's declared type
		// canonicalizes what later reads see.
		var ft *runtime.TypeDef
		if st, ix, ok := fr.Find(); ok {
			if fts := v.fieldTypedefs(st.Def); ix < len(fts) {
				ft = fts[ix]
			}
		}
		val = v.convertedPtrStore(f, ptrTd, val, ft)
	}
	if ir, ok := ur.(*runtime.IndexRef); ok && ptrTd != nil {
		var et *runtime.TypeDef
		if s := ir.Slice(); s != nil {
			et = v.elemTypedef(f, s.Typ)
		} else if m := ir.Map(); m != nil {
			et = v.elemTypedef(f, m.Typ)
		}
		val = v.convertedPtrStore(f, ptrTd, val, et)
	}
	// `*p = T{...}` overwrites the pointee in place: a pointer
	// receiver bound through an implicit `&v` (v.M(), x.f.M()) wraps
	// the variable's struct in a fresh cell, so rebinding that cell
	// would drop the store; copying the fields keeps the write visible
	// to every holder of the struct, like Go's memory overwrite.
	if v.overwriteStruct(ur, val) || v.overwriteArray(ur, val) {
		return
	}
	if !runtime.SetRef(ref, val) {
		f.trap("indirect store to non-pointer %T", ref)
	}
}

// readConverted returns dv, the value a pointer of type ptrTd points at, as
// the element type of ptrTd. A converted pointer re-types the storage on
// read: `(*uval)(&u)` reads the uint as uval.
func (v *VM) readConverted(f *frame, ptrTd *runtime.TypeDef, dv runtime.Value) runtime.Value {
	if v.unsafePtrTd(ptrTd) {
		// gc rejects `*u` ("cannot indirect u") —
		// converting back to *T is the only dereference.
		f.trap("cannot indirect %s", tdName(ptrTd))
	}
	et := v.elemTypedef(f, ptrTd)
	if et == nil {
		return dv
	}
	if ut := v.peelNamed(et); ut != nil && ut.HostNew == nil && et.HostScalar == nil && ut.Kind != runtime.KindInterface && !et.IfaceBase {
		// *(*int64)(&d) of a time.Duration
		pv := runtime.Unwrap(dv)
		if _, ok := runtime.NamedScalar(pv); ok {
			return v.coerce(f, runtime.PlainScalar(pv), et)
		}
	}
	if w, ok := v.pointerWord(et, dv); ok {
		return w
	}
	if w, ok := v.sliceAs(f, et, dv); ok {
		return w
	}
	// The conversion already proved the pointee shapes identical, so
	// re-tag rather than coerce — assignability would reject two named
	// types.
	if dtd := v.typeOfValue(dv); dtd != nil && tagIsNamed(et) && v.tdShapeEq(dtd, et) {
		if _, isNil := asTypedNil(dv); isNil {
			return &runtime.TypedNil{Typ: et}
		}
		return runtime.Tag(et, dv) // Tag unwraps internally
	}
	if _, isStruct := runtime.Unwrap(dv).(*runtime.Struct); isStruct && tagIsNamed(et) {
		// only the field tags differ, which a conversion ignores
		if cv, err := v.convertFrom(et, runtime.Unwrap(dv), nil); err == nil {
			return cv
		}
	}
	return v.coerce(f, dv, et)
}

// pointerWord returns dv, the value of a variable that is one pointer in Go,
// as the pointer type et a converted pointer reads it as:
// *(*unsafe.Pointer)(unsafe.Pointer(&m)) of a map, *(**int32)(p) of a *Enum.
// ok is false when dv is no such variable or et no such type, and when dv is
// an et already.
func (v *VM) pointerWord(et *runtime.TypeDef, dv runtime.Value) (w runtime.Value, ok bool) {
	isUnsafe := v.unsafePtrTd(et)
	if ut := v.peelNamed(et); !isUnsafe && (ut == nil || ut.Kind != runtime.KindPointer) {
		return nil, false
	}
	switch x := runtime.Unwrap(dv).(type) {
	case nil, runtime.Nil, *runtime.IfaceNil:
		return &runtime.TypedNil{Typ: et}, true
	case *runtime.TypedNil:
		if k := v.peelNamed(x.Typ); k != nil && k.Kind == runtime.KindSlice {
			return nil, false // three words
		}
		return &runtime.TypedNil{Typ: et}, true
	case *runtime.Map, *runtime.Chan, *runtime.Function, *runtime.Closure, *runtime.BoundMethod, *runtime.BuiltinFunc:
		if addr, ok := runtime.AddrOf(x); ok && isUnsafe {
			return runtime.Tag(et, int64(uintptr(addr))), true
		}
		return nil, false
	}
	if isUnsafe || !isScriptRef(dv) {
		return nil, false
	}
	if pt := v.pointeeTag(dv); pt != nil && v.sameTypeDef(pt, v.elemTypedef(v.topFrame(), et)) {
		return nil, false
	}
	p, err := v.convertPointer(et, dv, true)
	return p, err == nil
}

// pointerElem returns the pointer type that one element of the slice type td
// is, or is a struct of: []*T, []unsafe.Pointer, []struct{ p unsafe.Pointer }.
// st is that struct.
func (v *VM) pointerElem(f *frame, td *runtime.TypeDef) (pt, st *runtime.TypeDef) {
	ut := v.peelNamed(td)
	if ut == nil || ut.Kind != runtime.KindSlice || ut.HostNew != nil {
		return nil, nil
	}
	pt = v.elemTypedef(f, ut)
	u := v.peelNamed(pt)
	if u != nil && u.Kind == runtime.KindStruct && u.HostNew == nil && len(u.Fields) == 1 {
		fts := v.fieldTypedefs(pt)
		if len(fts) != 1 {
			return nil, nil
		}
		st, pt = pt, fts[0]
		u = v.peelNamed(pt)
	}
	if !v.unsafePtrTd(pt) && (u == nil || u.Kind != runtime.KindPointer) {
		return nil, nil
	}
	return pt, st
}

// sliceAs returns dv, a slice, as the slice type et that a converted pointer
// reads it as, when the elements of both are pointers or numbers stored alike:
// *(*[]pointer)(unsafe.Pointer(&msgs)), *(*[]int32)(unsafe.Pointer(&enums)),
// as protobuf does. A store into an element of the result reaches dv.
func (v *VM) sliceAs(f *frame, et *runtime.TypeDef, dv runtime.Value) (runtime.Value, bool) {
	from := valueTypedef(dv)
	if tn, ok := asTypedNil(dv); ok {
		from = tn.Typ
	}
	if from == nil || v.sameTypeDef(from, et) {
		return nil, false
	}
	to, back := v.elemAs(f, from, et), v.elemAs(f, et, from)
	if to == nil || back == nil {
		return nil, false
	}
	if _, ok := asTypedNil(dv); ok {
		return &runtime.TypedNil{Typ: et}, true
	}
	s, ok := runtime.Unwrap(dv).(*runtime.Slice)
	if !ok || s.Host.IsValid() || s.Virtual() {
		return nil, false
	}
	elems := make([]runtime.Value, s.Len())
	host := make([]runtime.AliasElem, len(elems))
	for i := range elems {
		elems[i] = to(s.Elem(int64(i)))
		host[i].Store = func(x runtime.Value) { s.SetElem(int64(i), back(x)) }
	}
	out := runtime.NewSlice(elems, et)
	out.Host = hostbridge.RVOf(host)
	return out, true
}

// elemAs returns the conversion of an element of the slice type from to one
// of the slice type to, or nil where the memory of the two differs.
func (v *VM) elemAs(f *frame, from, to *runtime.TypeDef) func(runtime.Value) runtime.Value {
	if fp, fst := v.pointerElem(f, from); fp != nil {
		tp, tst := v.pointerElem(f, to)
		if tp == nil {
			return nil
		}
		return func(x runtime.Value) runtime.Value { return v.pointerAs(f, x, fst, tp, tst) }
	}
	uf, ut := v.peelNamed(from), v.peelNamed(to)
	if uf == nil || ut == nil || uf.Kind != runtime.KindSlice || ut.Kind != runtime.KindSlice || uf.HostNew != nil || ut.HostNew != nil {
		return nil
	}
	fe, te := v.elemTypedef(f, uf), v.elemTypedef(f, ut)
	if v.isArray(fe) || v.numberFormat(fe) == 0 || v.underlyingShape(fe) != v.underlyingShape(te) || v.sameTypeDef(fe, te) {
		return nil
	}
	return func(x runtime.Value) runtime.Value {
		y, err := v.convertFrom(te, x, fe)
		if err != nil {
			f.trapErr(err)
		}
		return y
	}
}

// pointerAs converts x, a pointer or a struct xst of one, to the pointer type
// pt, or a struct st of one.
func (v *VM) pointerAs(f *frame, x runtime.Value, xst, pt, st *runtime.TypeDef) runtime.Value {
	if xst != nil {
		s, ok := runtime.Unwrap(x).(*runtime.Struct)
		if !ok || len(s.Fields) != 1 {
			f.trap("cannot use %s as %s", typeNameOf(x), tdName(pt))
		}
		x = s.Fields[0]
	}
	if w, ok := v.pointerWord(pt, x); ok {
		x = w
	} else if n, isNamed := x.(*runtime.Named); v.unsafePtrTd(pt) || isNamed && v.unsafePtrTd(n.Typ) {
		w, err := v.convertPointer(pt, x, true)
		if err != nil {
			f.trapErr(err)
		}
		x = w
	}
	if st == nil {
		return x
	}
	return &runtime.Struct{Def: st, Fields: []runtime.Value{x}}
}

// convertedPtrStore computes the stored representation of a write made
// through a converted pointer. The value first satisfies the pointer
// view's element type, then converts back to the storage location's own
// declared element type so interface payloads and container tags survive.
func (v *VM) convertedPtrStore(f *frame, ptrTd *runtime.TypeDef, val runtime.Value, storageTd *runtime.TypeDef) runtime.Value {
	var et *runtime.TypeDef
	if et = v.elemTypedef(f, ptrTd); et != nil {
		val = v.coerce(f, val, et)
	}
	if storageTd != nil {
		if _, ok := runtime.Unwrap(val).(*runtime.TypedNil); ok {
			return &runtime.TypedNil{Typ: storageTd}
		}
		if w, ok := v.pointerWord(storageTd, val); ok {
			return w
		}
		if w, ok := v.sliceAs(f, storageTd, val); ok {
			out := runtime.Unwrap(w).(*runtime.Slice)
			out.Host = hostbridge.Value{}
			return out
		}
		stored, err := v.convertFrom(storageTd, val, et)
		if err != nil {
			f.trapErr(err)
		}
		return stored
	}
	// Without a known storage type there is nothing to convert back to;
	// drop only the conversion view so a nested dynamic type survives.
	for {
		n, ok := val.(*runtime.Named)
		if !ok || et == nil || !v.sameTypeDef(n.Typ, et) {
			return val
		}
		val = n.V
	}
}

// overwriteStruct stores val into the struct a `*p` target already
// holds, field by field, when both are structs of the same type. It
// reports false (leaving the store to SetRef) for any other shape.
func (v *VM) overwriteStruct(ref, val runtime.Value) bool {
	if dr, ok := ref.(*runtime.DerefRef); ok {
		loc, ok := runtime.Deref(dr.Ptr)
		if !ok {
			return false
		}
		ref = loc
	}
	c, ok := ref.(*runtime.Cell)
	if !ok {
		return false
	}
	if v.overwriteArray(c, val) {
		return true
	}
	dst, ok := c.Elem.(*runtime.Struct)
	if !ok || v.ifaceTypedef(c.Typ) {
		return false
	}
	src, ok := runtime.Copy(val).(*runtime.Struct)
	if !ok || src.Def != dst.Def || len(src.Fields) != len(dst.Fields) {
		return false
	}
	copy(dst.Fields, src.Fields)
	return true
}

// overwriteArray is [overwriteInPlace] for the variable ref names. The
// cell's backing is shared with slice views (`s := x[:]`) and
// (*[N]T)(s) conversion results, so rebinding it would detach those
// aliases where Go's memory overwrite keeps them (`*p = arr` on
// `p := &x`, `q := (*[N]T)(s); *q = arr`, and plain `x = arr` alike).
func (v *VM) overwriteArray(ref, val runtime.Value) bool {
	if dr, ok := ref.(*runtime.DerefRef); ok {
		loc, ok := runtime.Deref(dr.Ptr)
		if !ok {
			return false
		}
		ref = loc
	}
	c, ok := ref.(*runtime.Cell)
	if !ok {
		return false
	}
	return v.overwriteInPlace(c.Typ, c.Elem, val)
}

// overwriteInPlace stores a copy of val into old, the value a variable,
// field or element declared as td holds (td nil when unknown), when both are arrays of the same length or
// structs of the same type that hold an array: a slice view or an element
// pointer (`&s.a[i]`) refers to the array's backing, which has to stay.
// It reports false, leaving old alone, for every other shape, and for an
// interface, whose store replaces the dynamic type as well.
func (v *VM) overwriteInPlace(td *runtime.TypeDef, old, val runtime.Value) bool {
	return holdsArray(val) && sameShape(old, val) && v.overwriteCopied(td, old, runtime.Copy(val))
}

// OverwriteSlot implements [runtime.SlotOverwriter].
func (v *VM) OverwriteSlot(td *runtime.TypeDef, old, val runtime.Value) bool {
	return v.overwriteInPlace(td, old, val)
}

// ownArrays returns args with each one that holds an array copied: a call
// that runs later, or a callee that keeps its arguments, must not see a
// store the caller makes afterwards. args itself may be a script slice's
// backing and is left alone.
func ownArrays(args []runtime.Value) []runtime.Value {
	owned := false
	for i, a := range args {
		if holdsArray(a) {
			if !owned {
				args, owned = slices.Clone(args), true
			}
			args[i] = valueCopy(a)
		}
	}
	return args
}

// holdsArray reports whether storing v writes an array: v is one, or a
// struct with one among its fields, at any depth.
func holdsArray(v runtime.Value) bool {
	switch x := v.(type) {
	case *runtime.Named:
		return holdsArray(x.V)
	case *runtime.Slice:
		return runtime.ArrayTypedef(x.Typ) && !x.Virtual()
	case *runtime.Struct:
		return slices.ContainsFunc(x.Fields, holdsArray)
	}
	return false
}

// sameShape reports whether a value like val can be written over old
// without replacing it.
func sameShape(old, val runtime.Value) bool {
	switch d := runtime.Unwrap(old).(type) {
	case *runtime.Slice:
		s, ok := runtime.Unwrap(val).(*runtime.Slice)
		return ok && runtime.ArrayTypedef(d.Typ) && runtime.ArrayTypedef(s.Typ) && !d.Virtual() && !s.Virtual() && d.Len() == s.Len()
	case *runtime.Struct:
		s, ok := runtime.Unwrap(val).(*runtime.Struct)
		return ok && len(d.Fields) == len(s.Fields) && (d.Def == s.Def || runtime.TypIdenticalStrict(d.Def, s.Def))
	}
	return false
}

// overwriteCopied writes val, which nothing else refers to, over old.
// Arrays and structs inside it recurse: `x[0][:]` slices into the inner
// array's backing, and swapping the inner *Slice would leave that view on
// the stale one.
func (v *VM) overwriteCopied(td *runtime.TypeDef, old, val runtime.Value) bool {
	if !holdsArray(val) || !sameShape(old, val) || v.ifaceTypedef(td) {
		return false
	}
	switch s := runtime.Unwrap(val).(type) {
	case *runtime.Slice:
		d := runtime.Unwrap(old).(*runtime.Slice)
		var et *runtime.TypeDef
		if _, compact := s.Bytes(); !compact && slices.ContainsFunc(s.Elems(), holdsArray) {
			et = v.elemTypedef(nil, d.Typ)
		}
		for i := range d.Len() {
			if e := s.Elem(i); !v.overwriteCopied(et, d.Elem(i), e) {
				d.SetElem(i, e)
			}
		}
	case *runtime.Struct:
		d := runtime.Unwrap(old).(*runtime.Struct)
		fts := v.fieldTypedefs(d.Def)
		for i, e := range s.Fields {
			var ft *runtime.TypeDef
			if i < len(fts) {
				ft = fts[i]
			}
			if !v.overwriteCopied(ft, d.Fields[i], e) {
				d.Fields[i] = e
			}
		}
	}
	return true
}

// Member implements [runtime.VMCaller].
func (v *VM) Member(base runtime.Value, name string) (m runtime.Value, ok bool) {
	// selectMember over a dummy frame, reporting failure instead of
	// trapping so host intrinsics can probe for optional members.
	defer func() {
		if r := recover(); r != nil {
			m, ok = nil, false
			if p, isPanic := r.(*runtime.Panic); isPanic && p.Error() == runtime.NilDerefPanic().Error() {
				if bf := v.nilEmbedMethod(base, name); bf != nil {
					m, ok = bf, true
				}
			}
		}
	}()
	return v.selectMember(v.memberFrame(), base, name), true
}

// nilEmbedMethod is the method name that base promotes from an embedded nil,
// or nil when it has no such method. go finds the method and panics in the
// call.
func (v *VM) nilEmbedMethod(base runtime.Value, name string) *runtime.BuiltinFunc {
	x := base
	if e, ok := runtime.Deref(x); ok {
		x = e
	}
	if _, isStruct := runtime.Unwrap(x).(*runtime.Struct); !isStruct || v.H.MethodInfoOf == nil {
		return nil
	}
	ms, err := v.H.MethodInfoOf(base)
	if err != nil || ms == nil || !ms.Names[name] {
		return nil
	}
	decl := ms.Funcs[name]
	if decl == nil {
		decl = &runtime.Function{Name: name}
	}
	return &runtime.BuiltinFunc{Name: name, NilEmbed: decl, Fn: func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
		panic(runtime.NilDerefPanic())
	}}
}

// memberFrame is a frame for running an operation outside script code.
func (v *VM) memberFrame() *frame {
	return &frame{fn: &runtime.Function{Name: "<member>"}, v: v, base: len(v.vals)}
}

// AssertsTo implements [runtime.TypeAsserter].
func (v *VM) AssertsTo(x runtime.Value, td *runtime.TypeDef) bool {
	return v.typeMatches(v.memberFrame(), td, x)
}

// StorePointer implements [runtime.PointerStorer].
func (v *VM) StorePointer(ptr, val runtime.Value) {
	v.assignRef(v.memberFrame(), &runtime.DerefRef{Ptr: &runtime.Cell{Elem: ptr}}, val)
}

// MethodSetOf implements [runtime.VMCaller]. The set is nil when [Hooks]
// provide no method-set lookup or the lookup fails.
func (v *VM) MethodSetOf(x runtime.Value) (map[string]bool, bool) {
	if v.H.MethodSetOf != nil {
		if set, unsure, err := v.H.MethodSetOf(x); err == nil {
			return set, unsure
		}
	}
	if v.H.MethodsOf == nil {
		return nil, false
	}
	set, err := v.H.MethodsOf(x)
	if err != nil {
		return nil, true // unsure: don't gate on a failed lookup
	}
	return set, false
}

// Package implements [runtime.VMCaller]: the package of the innermost
// running frame, i.e. the builtin's caller.
func (v *VM) Package() *runtime.Package {
	if n := len(v.frames); n > 0 {
		if fn := v.frames[n-1].fn; fn != nil {
			return fn.Pkg
		}
	}
	return nil
}

// TypeOf implements [runtime.VMCaller].
func (v *VM) TypeOf(x runtime.Value) *runtime.TypeDef {
	return v.typeOfValue(x)
}

// ResolveType implements [runtime.VMCaller] by delegating to
// [Hooks].ResolveType; it fails when that hook is nil.
func (v *VM) ResolveType(td *runtime.TypeDef, x ast.Expr) (*runtime.TypeDef, error) {
	if v.H.ResolveType == nil {
		return nil, fmt.Errorf("cannot resolve type %T", x)
	}
	return v.H.ResolveType(td, x)
}

// FieldTypes implements [runtime.VMCaller] by delegating to
// [Hooks].FieldTypes; it fails when that hook is nil.
func (v *VM) FieldTypes(td *runtime.TypeDef) ([]*runtime.TypeDef, error) {
	if v.H.FieldTypes == nil {
		return nil, fmt.Errorf("cannot resolve field types")
	}
	return v.H.FieldTypes(td)
}

// Underlying implements [runtime.VMCaller] by delegating to
// [Hooks].Underlying; it fails when that hook is nil.
func (v *VM) Underlying(td *runtime.TypeDef) (*runtime.TypeDef, error) {
	if v.H.Underlying == nil {
		return nil, fmt.Errorf("cannot resolve underlying type")
	}
	return v.H.Underlying(td)
}

// AliasOf delegates to [Hooks].AliasOf; it fails when that hook is nil.
func (v *VM) AliasOf(td *runtime.TypeDef) (*runtime.TypeDef, error) {
	if v.H.AliasOf == nil {
		return nil, fmt.Errorf("cannot resolve alias type")
	}
	return v.H.AliasOf(td)
}

// ElemOf implements [runtime.VMCaller] by delegating to [Hooks].ElemOf;
// it fails when that hook is nil.
func (v *VM) ElemOf(td *runtime.TypeDef) (*runtime.TypeDef, error) {
	if v.H.ElemOf == nil {
		return nil, fmt.Errorf("cannot resolve element type")
	}
	return v.H.ElemOf(td)
}

// Copy implements [runtime.VMCaller]. A constant operand is materialized
// to a concrete value.
func (v *VM) Copy(x runtime.Value) runtime.Value {
	// A riding constant (T(c), which stays a constant inside expressions)
	// materializes at this assignment boundary so stored elements carry
	// concrete values.
	if u, ok := constPayload(x); ok {
		f := v.topFrame()
		if n, isN := x.(*runtime.Named); isN {
			return valueCopy(v.materializeConst(f, u, n.Typ))
		}
		return valueCopy(v.materialize(f, u))
	}
	return valueCopy(x)
}

// runInit executes a package __init__ function as a nested call on this VM.
func (v *VM) runInit(fn *runtime.Function) error {
	defer v.enterInit(fn)()
	_, err := v.call(fn, nil, nil, nil)
	return err
}

// enterInit makes a package's __init__ run in the package's scope until the
// returned func runs; any other function keeps the current scope.
func (v *VM) enterInit(fn *runtime.Function) func() {
	if !fn.PkgInit {
		return func() {}
	}
	runtime.SetInitGoroutine(fn.Pkg, goroutineID())
	outer := v.initScope.Load()
	v.initScope.Store(runtime.InitCallerFor(fn.Pkg).Scope)
	return func() { v.initScope.Store(outer) }
}

// InitCaller answers [runtime.InitCallerOf].
func (v *VM) InitCaller() runtime.InitCaller {
	return runtime.InitCaller{Scope: v.initScope.Load(), Wait: v.waitInit}
}

// ensureReady initializes p, or waits for the goroutine doing so, before
// code of p runs or its storage is used. Code that is part of p's own
// initializer goes on with p as it is.
func (v *VM) ensureReady(p *runtime.Package) error {
	return v.ensureReadyFor(p, false)
}

// ensureReadyFor is [VM.ensureReady] for code that uses p without having
// touched a member of it. handed reports whether p's running initializer may
// have handed that code a value, by a channel to a goroutine it did not
// start, say. If so, and the initializer in turn waits for the outcome, the
// wait ends and this goroutine takes part in the initializer.
func (v *VM) ensureReadyFor(p *runtime.Package, handed bool) error {
	by := v.InitCaller()
	if handed {
		by.Wait = func(p *runtime.Package, done <-chan struct{}) bool {
			stuck := make(chan struct{})
			if waitInit(v.proc.Load(), p, done, stuck) {
				return true
			}
			v.joinInit(p)
			return false
		}
	}
	return runtime.EnsureReadyIn(p, by, v.runInit)
}

// joinInit makes the running goroutine part of p's initializer.
func (v *VM) joinInit(p *runtime.Package) { v.initScope.Store(v.initScope.Load().Join(p)) }

// waitInit is the [runtime.InitCaller] wait of code running on v.
func (v *VM) waitInit(p *runtime.Package, done <-chan struct{}) bool {
	return waitInit(v.proc.Load(), p, done, nil)
}

// waitInit waits until p's initializer closes done. The goroutine counts as
// parked, so an initializer that cannot go on is reported as a deadlock,
// unless stuck is given: then that is closed instead, and waitInit returns
// false.
func waitInit(proc *process.Proc, p *runtime.Package, done <-chan struct{}, stuck chan struct{}) bool {
	if proc == nil {
		<-done
		return true
	}
	gid := goroutineID()
	defer proc.Unpark(gid)
	for {
		// proc cannot tell whether an initializer is stuck that runs in
		// another process or has not started yet: look again later.
		known := proc.Has(runtime.InitGoroutine(p))
		var again <-chan time.Time
		if !known {
			again = time.After(initWaitPoll)
		}
		proc.Park(gid, process.Wake{Misc: !known, Stuck: stuck})
		select {
		case <-done:
			return true
		case <-stuck:
			return false
		case <-proc.Done():
			panic(procExit{})
		case <-again:
			proc.Unpark(gid)
		}
	}
}

// initWaitPoll is how often [waitInit] looks for the initializer.
const initWaitPoll = 50 * time.Millisecond

// needsReady reports whether [VM.ensureReady] has anything to do for p.
func (v *VM) needsReady(p *runtime.Package) bool {
	if p == nil || p.Index == nil || p.LazyInit {
		return false
	}
	st := p.State()
	return st < runtime.Initializing || st == runtime.Initializing && !v.initScope.Load().Has(p)
}

// zeroValue returns the Go zero value of a typedef: runtime.Zero plus a
// recursive fill of struct fields by their declared types via the
// FieldTypes hook (`var s Sq` -> Sq{Side: 0}, matching Go). Fields whose
// types don't resolve stay NIL. Ancestor typedefs are pinned so a
// recursive struct shape bottoms out instead of diverging.
func (v *VM) zeroValue(f *frame, td *runtime.TypeDef) runtime.Value {
	return v.zeroSeen(f, td, map[*runtime.TypeDef]bool{})
}

func (v *VM) zeroSeen(f *frame, td *runtime.TypeDef, seen map[*runtime.TypeDef]bool) runtime.Value {
	if td == nil || seen[td] {
		return runtime.NIL
	}
	if runtime.PredeclaredBasic(td) {
		return v.wrapZero(td, runtime.Zero(td))
	}
	seen[td] = true
	defer delete(seen, td) // sibling fields may share a type
	orig := td
	// Named basics peel to their underlying typedef so `type S string`
	// zeros as "" and `type A B` chains resolve transitively. The cap
	// keeps a self-referential chain from looping forever.
	td = v.peelNamed(td)
	// a nil interface value is a typed nil of the interface kind: it
	// compares equal to nil and to other nil interfaces, but a typed
	// nil boxed in an interface (*ET)(nil) does NOT equal it.
	if td.Kind == runtime.KindInterface {
		return &runtime.IfaceNil{Typ: td}
	}
	if td.HostNew != nil && td.Kind == runtime.KindArray {
		// a named host array's zero is its host value, preserving the
		// method set; materializing it as a script slice would drop them.
		return v.wrapZero(orig, runtime.Zero(td))
	}
	// an array typedef materializes a fixed-length slice of element
	// zeros — `var a [3]int` yields [0 0 0], not a nil slice.
	if n, isArr := v.arrayLen(f, td); isArr {
		et := v.elemTypedef(f, td)
		if runtime.TypIdenticalStrict(et, runtime.BasicTypedef("byte")) {
			return v.wrapZero(orig, runtime.NewByteSlice(make([]byte, n), td))
		}
		zv := v.zeroSeen(f, et, seen)
		el := make([]runtime.Value, n)
		for i := range el {
			el[i] = valueCopy(zv)
		}
		return v.wrapZero(orig, runtime.NewSlice(el, td))
	}
	if runtime.ArrayTypedef(td) {
		if info := runtime.ArrayASTInfoOf(td); f != nil && info != nil && info.Type.Len != nil {
			f.trap("cannot evaluate the array length of %s", tdName(td))
		}
	}
	z := runtime.Zero(td)
	s, ok := z.(*runtime.Struct)
	if ok && v.H.FieldTypes != nil {
		fts, err := v.H.FieldTypes(td)
		if err != nil {
			if f != nil {
				f.trap("zero of %s: %s", tdName(td), err)
			}
			return v.wrapZero(orig, z)
		}
		for i := range s.Fields {
			if i < len(fts) && fts[i] != nil {
				s.Fields[i] = v.zeroSeen(f, fts[i], seen)
			}
		}
	}
	return v.wrapZero(orig, z)
}

// wrapZero restores the declared identity on a zero value built from the
// peeled underlying typedef: a declared named basic type gets a Named tag
// (`var x MyInt` reads as MyInt, not int64), while a nilable zero re-tags
// its TypedNil to the declared name (`var p P2` where P2's underlying is
// a pointer type). The sized builtins tag by the same rule coerceConcrete
// uses, so `var u uint8` and `var i int64` keep their declared width.
func (v *VM) wrapZero(td *runtime.TypeDef, z runtime.Value) runtime.Value {
	if td.Kind != runtime.KindNamedBasic ||
		!(declaredType(td) || sizedIntName(td.Name) ||
			td.Name == "int64" || td.Name == "float32") {
		return z
	}
	if _, ok := z.(*runtime.TypedNil); ok {
		return &runtime.TypedNil{Typ: td}
	}
	if _, ok := z.(runtime.Nil); ok {
		return z
	}
	return runtime.TagShared(td, z)
}

// Zero implements [runtime.VMCaller].
func (v *VM) Zero(td *runtime.TypeDef) runtime.Value {
	return v.zeroSeen(nil, td, map[*runtime.TypeDef]bool{})
}

// topFrame returns the innermost running frame — the caller whose locals
// may hold a function-local typedef — or nil outside a call.
func (v *VM) topFrame() *frame {
	if n := len(v.frames); n > 0 {
		return v.frames[n-1]
	}
	return nil
}

// ElemZero implements [runtime.VMCaller]: the zero value make() fills a
// new slice with.
func (v *VM) ElemZero(td *runtime.TypeDef) runtime.Value {
	et := v.elemTypedef(v.topFrame(), td)
	if et == nil {
		return runtime.NIL
	}
	return v.zeroSeen(nil, et, map[*runtime.TypeDef]bool{})
}

// ArrayLenOf implements [runtime.VMCaller].
func (v *VM) ArrayLenOf(td *runtime.TypeDef) (int64, bool) {
	return v.arrayLen(v.topFrame(), td)
}
