package vm

import (
	"sync"
	"sync/atomic"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/process"
	"github.com/podhmo/minigo/internal/runtime"
)

// hostLockMethod returns method name of hv, a sync.Mutex, sync.RWMutex or
// sync.Cond, in a form that keeps the lock table of the calling process, or
// nil for any other method. slow is the plain call, which a caller without a
// process gets.
func hostLockMethod(hv any, name string, slow hostCall) hostCall {
	switch l := hv.(type) {
	case *sync.Mutex:
		key := process.Lock{On: l}
		switch name {
		case "Lock":
			return lockCall(key, name, l.TryLock, l.Lock, l.Unlock, slow)
		case "TryLock":
			return tryLockCall(key, l.TryLock, l.Unlock, slow)
		case "Unlock":
			return unlockCall(key, l.Unlock, slow)
		}
	case *sync.RWMutex:
		key := process.Lock{On: l}
		read := process.Lock{On: l, Read: true}
		switch name {
		case "Lock":
			return lockCall(key, name, l.TryLock, l.Lock, l.Unlock, slow)
		case "TryLock":
			return tryLockCall(key, l.TryLock, l.Unlock, slow)
		case "Unlock":
			return unlockCall(key, l.Unlock, slow)
		case "RLock":
			return lockCall(read, name, l.TryRLock, l.RLock, l.RUnlock, slow)
		case "TryRLock":
			return tryLockCall(read, l.TryRLock, l.RUnlock, slow)
		case "RUnlock":
			return unlockCall(read, l.RUnlock, slow)
		}
	case *sync.Cond:
		if name != "Wait" {
			return nil
		}
		switch l.L.(type) {
		case *sync.Mutex, *sync.RWMutex:
			return condWaitCall(l, slow)
		}
	}
	return nil
}

type hostCall = func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error)

// lockCall takes a free lock at once. It waits for one that is held on a
// helper goroutine, which the end of the process does not stop. That end can
// unwind the caller while the helper gets the lock, so whichever of the two
// comes second gives it back.
func lockCall(key process.Lock, name string, try func() bool, lock, unlock func(), slow hostCall) hostCall {
	return func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		vc = bindCaller(vc)
		p := procOf(vc)
		if p == nil || len(args) != 0 {
			return slow(vc, args)
		}
		if try() {
			holdOrExit(p, key, unlock)
			return runtime.NIL, nil
		}
		release := func() {
			if p.ReleaseLock(key) {
				unlock()
			}
		}
		var first atomic.Bool // set by the helper with the lock or the unwound caller
		wait := func() {
			lock()
			holdOrExit(p, key, unlock)
			if !first.CompareAndSwap(false, true) {
				release()
			}
		}
		returned := false
		defer func() {
			if !returned && !first.CompareAndSwap(false, true) {
				release()
			}
		}()
		r, err := callReflectFunc(name, hostbridge.RVOf(wait), vc, args)
		returned = true
		return r, err
	}
}

func tryLockCall(key process.Lock, try func() bool, unlock func(), slow hostCall) hostCall {
	return func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		p := procOf(bindCaller(vc))
		if p == nil || len(args) != 0 {
			return slow(vc, args)
		}
		if !try() {
			return false, nil
		}
		holdOrExit(p, key, unlock)
		return true, nil
	}
}

// unlockCall unlocks, unless the process has ended and none of its
// goroutines holds the lock. Before that, unlocking a free lock stays the
// fatal error it is in Go.
func unlockCall(key process.Lock, unlock func(), slow hostCall) hostCall {
	return func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		p := procOf(bindCaller(vc))
		if p == nil || len(args) != 0 {
			return slow(vc, args)
		}
		if p.ReleaseLock(key) || !p.Ended() {
			unlock()
		}
		return runtime.NIL, nil
	}
}

// condWaitCall is Wait of a Cond whose lock the table knows. The lock is free
// while Wait waits.
func condWaitCall(c *sync.Cond, slow hostCall) hostCall {
	key := process.Lock{On: c.L}
	return func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		vc = bindCaller(vc)
		p := procOf(vc)
		if p == nil || len(args) != 0 {
			return slow(vc, args)
		}
		wait := func() {
			if !p.ReleaseLock(key) && p.Ended() {
				panic(procExit{}) // the deferred Unlock came first
			}
			c.Wait()
			holdOrExit(p, key, c.L.Unlock)
		}
		return callReflectFunc("Wait", hostbridge.RVOf(wait), vc, args)
	}
}

// holdOrExit records a lock just taken. When the process has ended it gives
// the lock back and unwinds.
func holdOrExit(p *process.Proc, key process.Lock, unlock func()) {
	if !p.HoldLock(key) {
		unlock()
		panic(procExit{})
	}
}
