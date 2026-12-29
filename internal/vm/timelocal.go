package vm

import (
	"time"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
)

// TimeLocal is the time.Local of the engine that runs vc: the location the
// script assigned to it, or the host's.
func TimeLocal(vc runtime.CallerRef) *time.Location {
	if v := vmOf(vc); v != nil && v.H.TimeLocal != nil {
		return v.H.TimeLocal()
	}
	return time.Local
}

// InTimeLocal is t, a time in the host's time.Local, in [TimeLocal].
func InTimeLocal(vc runtime.CallerRef, t time.Time) time.Time {
	if loc := TimeLocal(vc); loc != time.Local {
		return hostbridge.TimeIn(t, loc)
	}
	return t
}

// timeLocalMethod is the method Local of the time.Time hv. ok is false for
// another method or value.
func timeLocalMethod(hv any, name string) (call func(runtime.VMCaller, []runtime.Value) (runtime.Value, error), ok bool) {
	if name != "Local" {
		return nil, false
	}
	var t time.Time
	switch x := hv.(type) {
	case time.Time:
		t = x
	case *time.Time:
		if x == nil {
			return nil, false
		}
		t = *x
	default:
		return nil, false
	}
	return func(vc runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
		return &runtime.GoValue{V: InTimeLocal(vc, t.Local())}, nil
	}, true
}
