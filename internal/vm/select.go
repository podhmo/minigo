// select.go resolves and drives channel operations for the interpreter:
// the machinery itself lives in internal/hostbridge (chanops.go); here
// the frame-side capabilities it needs get bundled per call.
package vm

import (
	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/process"
	"github.com/podhmo/minigo/internal/runtime"
)

// chanHooks bundles the VM operations the hostbridge channel ops need:
// trap position, park bookkeeping, the process-done select arm, element
// zero values and typedef resolution, and managed-channel liveness.
func (v *VM) chanHooks(f *frame) *hostbridge.ChanHooks {
	return &hostbridge.ChanHooks{
		VC:     v,
		Trap:   f.trap,
		Select: v.parkedSelect,
		Done:   v.doneChan,
		ZeroValue: func(et *runtime.TypeDef) runtime.Value {
			return v.zeroValue(f, et)
		},
		ElemTypedef: func(td *runtime.TypeDef) *runtime.TypeDef {
			return v.elemTypedef(f, td)
		},
		Managed: func(ptr uintptr) bool {
			if p := v.proc.Load(); p != nil {
				managed, _ := p.ChanState(ptr)
				return managed
			}
			return false
		},
		Exit: func() any { return procExit{} },
	}
}

// parkedSelect runs a select without a default, parked for deadlock
// detection while it waits.
func (v *VM) parkedSelect(w process.Wake, cases []hostbridge.SelectCase) (int, hostbridge.Value, bool) {
	if v.H.Prof != nil {
		// A ready op never blocks, so all of its time is run time. Try it
		// unparked: the resync after a park would drop the time the OS
		// kept the thread off the CPU as if the op had waited.
		ready := append(cases[:len(cases):len(cases)], hostbridge.SelectCaseDefault())
		if chosen, rv, open := hostbridge.Select(ready); chosen < len(cases) {
			v.profCheck()
			return chosen, rv, open
		}
	}
	unpark := v.park(w)
	defer unpark() // also covers a send on a closed channel panicking
	return hostbridge.Select(cases)
}
