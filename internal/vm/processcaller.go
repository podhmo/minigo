package vm

import (
	"context"

	"github.com/podhmo/minigo/internal/process"
	"github.com/podhmo/minigo/internal/runtime"
)

// processCaller is the caller a host builtin may retain. Its execution methods
// keep the process in which it was obtained, even after the public VM is reused
// for another root Call. The other methods are execution-local: embedding the
// VM preserves the frame/type context of the host call currently running.
// bindProc keeps the process binding: the embedded *VM's bindProc would
// rebind this caller to the VM's *current* proc, but a retained
// processCaller must keep its own proc or a callback could run under a
// different process.
func (c processCaller) bindProc() runtime.VMCaller { return c }

type processCaller struct {
	*VM
	p *process.Proc
	// scope is the initializers the host call was part of. A callback that
	// they wait for has to get past them on another goroutine as well.
	scope *runtime.InitScope
}

// InitCaller answers [runtime.InitCallerOf].
func (c processCaller) InitCaller() runtime.InitCaller {
	return runtime.InitCaller{Scope: c.scope, Wait: func(p *runtime.Package, done <-chan struct{}) bool {
		return waitInit(c.p, p, done, nil)
	}}
}

// bindCaller leaves synchronous-only and foreign callers alone. A bare VM used
// outside a process keeps its existing host-driven behavior; calls executing
// script always have a process before crossing a host boundary.
func bindCaller(vc runtime.VMCaller) runtime.VMCaller {
	if b, ok := vc.(procBinder); ok {
		return b.bindProc()
	}
	return vc
}

// anchor makes an idle execution context tied to this process, never the root
// VM's current one. Its metadata/memos can also be used by a foreign callback's
// argument/result adapters without touching the original owner's frames.
func (c processCaller) anchor() *VM {
	v := &VM{H: c.H, task: c.task, tracebackMode: c.tracebackMode}
	v.proc.Store(c.p)
	v.initScope.Store(c.scope.Active())
	return v
}

func (c processCaller) Call(fn runtime.Value, args []runtime.Value) (runtime.Value, error) {
	return c.call(fn, args, false)
}

func (c processCaller) CallCatching(fn runtime.Value, args []runtime.Value) (runtime.Value, error) {
	return c.call(fn, args, true)
}

func (c processCaller) call(fn runtime.Value, args []runtime.Value, catch bool) (runtime.Value, error) {
	select {
	case <-c.p.Done():
		return nil, procExit{}
	default:
	}
	gid := goroutineID()
	c.callMu.Lock()
	if c.proc.Load() == c.p && c.callDepth > 0 && c.callGid == gid {
		// Same-owner synchronous reentry retains its frames and recovery
		// context. An idle or reused root is never a callback entry point.
		c.callDepth++
		c.callMu.Unlock()
		return c.callEntered(fn, args, nil, nil, catch)
	}
	c.callMu.Unlock()
	// Preserve the existing distinction between a blocking host helper's
	// joined reentry, a genuinely asynchronous panic, and FuncMap catching.
	failProc := !catch && !c.p.IsSyncCaller(gid)
	t := c.anchor().spawn(fn, args, nil, nil, failProc)
	err := t.Wait()
	return t.Result, err
}

// ProcessEnded implements [runtime.ProcessCaller].
func (c processCaller) ProcessEnded() bool {
	select {
	case <-c.p.Done():
		return true
	default:
		return false
	}
}

func (c processCaller) Spawn(fn runtime.Value, args []runtime.Value) *runtime.Task {
	return c.anchor().Spawn(fn, args)
}

func (c processCaller) Member(value runtime.Value, name string) (runtime.Value, bool) {
	return c.callbackVM().Member(value, name)
}

func (c processCaller) MethodSetOf(value runtime.Value) (map[string]bool, bool) {
	return c.callbackVM().MethodSetOf(value)
}

// Host interface/error proxies probe methods before invoking them. These two
// metadata operations may therefore happen on a retained caller off-owner.
func (c processCaller) strictMember(value runtime.Value, name string) (runtime.Value, bool) {
	return c.callbackVM().strictMember(value, name)
}

// StrictMember keeps strict selection on the callback's private metadata
// when a retained proxy invokes a method off the owner goroutine.
func (c processCaller) StrictMember(value runtime.Value, name string) (runtime.Value, bool) {
	return c.callbackVM().strictMember(value, name)
}

// callbackContext is for adapters that do work outside Call itself (method
// selection, marshaling returned values). Only the active owner may use its
// execution-local metadata. Foreign and stale callbacks get private metadata
// while retaining the same process-bound Call/Spawn capability.
func callbackContext(vc runtime.VMCaller) runtime.VMCaller {
	if a, ok := vc.(callbackAnchorer); ok {
		return a.callbackAnchor()
	}
	return vc
}

// callbackAnchor is the process-scoped callers' anchored-callback
// capability (P2-4): foreign and stale callbacks get private metadata
// while retaining the same process-bound Call/Spawn capability.
type callbackAnchorer interface {
	callbackAnchor() runtime.VMCaller
}

// ScriptContext returns the script value v as a host context if it has the
// methods of context.Context.
func ScriptContext(vc runtime.MemberCaller, v runtime.Value) (context.Context, bool) {
	return marshalHost.ScriptContext(vc, v)
}

// EnterHostCall makes vc the caller for the script values that the host kept
// from a process that has ended, until the returned function is called. A
// bound function that hands host code such values calls it.
func EnterHostCall(vc runtime.VMCaller) (leave func()) {
	if !process.AnyEnded() {
		return func() {}
	}
	return marshalHost.PushCallScope(bindCaller(vc))
}

// LiveMember is the caller for a script value that the host kept with vc. When
// the process of vc has ended, it is the caller of the innermost host call of
// this goroutine.
func LiveMember(vc runtime.MemberCaller) runtime.MemberCaller {
	return marshalHost.LiveMember(vc)
}

// callbackMemberContext is callbackContext for host proxies that only
// probe members and call them: the anchored result keeps at least its
// MemberCaller surface.
func callbackMemberContext(vc runtime.MemberCaller) runtime.MemberCaller {
	if a, ok := vc.(callbackAnchorer); ok {
		return a.callbackAnchor()
	}
	return vc
}

func (c processCaller) callbackAnchor() runtime.VMCaller {
	if v := c.callbackVM(); v != c.VM {
		return processCaller{VM: v, p: c.p, scope: c.scope}
	}
	return c
}

// callbackVM is the *VM whose metadata a callback running off its
// owner goroutine may use — an idle anchor, never the owner's frames.
func (c processCaller) callbackVM() *VM {
	gid := goroutineID()
	c.callMu.Lock()
	owner := c.proc.Load() == c.p && c.callDepth > 0 && c.callGid == gid
	c.callMu.Unlock()
	if !owner {
		return c.anchor()
	}
	return c.VM
}

// Caller capabilities over the VM's own types (P2-4): these replace
// the *VM/ownerCaller/processCaller type switches, so a foreign caller
// answers the same questions without downcasting. Embedded *VM gives
// ownerCaller and processCaller the shared answers for free; only the
// ones that differ get an explicit method.

// ownerVMBearer is a caller bound to a *VM — how vmOf reaches hooks
// and caches without a concrete-type switch.
type ownerVMBearer interface {
	ownerVM() *VM
}

func (v *VM) ownerVM() *VM { return v }

// procBinder binds a bare VM to the process it is currently inside.
type procBinder interface {
	bindProc() runtime.VMCaller
}

func (v *VM) bindProc() runtime.VMCaller {
	p := v.proc.Load()
	if p == nil {
		v.procBinding = nil
		v.procBindingProc = nil
		v.procBindingScope = nil
		return v
	}
	scope := v.initScope.Load().Active()
	if v.procBinding != nil && v.procBindingProc == p && v.procBindingScope == scope {
		return v.procBinding
	}
	bound := runtime.VMCaller(processCaller{VM: v, p: p, scope: scope})
	v.procBinding = bound
	v.procBindingProc = p
	v.procBindingScope = scope
	return bound
}

// currentProcBearer answers the caller's current proc — *VM and
// ownerCaller share the promoted answer; processCaller's proc is fixed
// at bind time instead.
type currentProcBearer interface {
	currentProc() *process.Proc
}

func (v *VM) currentProc() *process.Proc           { return v.proc.Load() }
func (c processCaller) currentProc() *process.Proc { return c.p }

// vcParker is the parkable callers' capability — park belongs to the
// VM regardless of which caller wrapper is held.
type vcParker interface {
	parkCaller(w process.Wake) func()
}

func (v *VM) parkCaller(w process.Wake) func() { return v.park(w) }
