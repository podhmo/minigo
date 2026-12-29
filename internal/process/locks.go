package process

import "sync"

// Lock names one side of a host lock: the sync.Mutex or sync.RWMutex On
// points to, held for reading or not.
type Lock struct {
	On   any
	Read bool
}

// lockTable counts the host locks that the goroutines of a process hold. A
// goroutine that the end of its process stops still runs its deferred calls,
// possibly at a point where it had given a lock up for a moment. Unlocking a
// lock that nobody holds is a fatal error of the host, so the table decides
// whether there is anything left to unlock.
type lockTable struct {
	mu   sync.Mutex
	held map[Lock]int
}

// Ended reports whether the process has ended.
func (p *Proc) Ended() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// HoldLock records that a goroutine of the process took l. It reports false,
// and records nothing, when the process has ended: nobody is left to use the
// lock, so the caller has to give it back.
func (p *Proc) HoldLock(l Lock) bool {
	t := &p.locks
	t.mu.Lock()
	defer t.mu.Unlock()
	if p.Ended() {
		return false
	}
	if t.held == nil {
		t.held = map[Lock]int{}
	}
	if l.Read {
		t.held[l]++
	} else {
		t.held[l] = 1 // also when the host unlocked it unnoticed before
	}
	return true
}

// ReleaseLock takes back one HoldLock of l, by whichever goroutine, and
// reports whether there was one. The caller then unlocks l.
func (p *Proc) ReleaseLock(l Lock) bool {
	t := &p.locks
	t.mu.Lock()
	defer t.mu.Unlock()
	n := t.held[l]
	if n == 0 {
		return false
	}
	if n == 1 {
		delete(t.held, l)
	} else {
		t.held[l] = n - 1
	}
	return true
}
