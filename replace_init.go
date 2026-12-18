package minigo

import "github.com/podhmo/minigo/internal/runtime"

// sourceReplacementInitWrapper restores the initialization guarantee around
// a pre-seeded replacement. The replacement sits in Globals before the
// package initializes, so member lookup would otherwise return it through
// the lazy early path. The first call completes the target package's
// initialization on the calling VM, initializes a script replacement's own
// package, then forwards to the replacement. EnsureReadyRun is owner-aware:
// a call reached from an initializer on the same goroutine proceeds instead
// of deadlocking initOnce.
func sourceReplacementInitWrapper(p *runtime.Package, name string, replacement runtime.Value) runtime.Value {
	return &runtime.BuiltinFunc{
		Name:     p.Path + "." + name,
		Forwards: true,
		Fn: func(vm runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			runInit := func(fn *runtime.Function) error {
				_, err := vm.Call(fn, nil)
				return err
			}
			if p.Index != nil && !p.LazyInit {
				if err := runtime.EnsureReadyRun(p, runInit); err != nil {
					return nil, err
				}
			}
			if fn := replacementFunc(replacement); fn != nil && fn.Pkg != nil && fn.Pkg != p && fn.Pkg.Index != nil && !fn.Pkg.LazyInit {
				if err := runtime.EnsureReadyRun(fn.Pkg, runInit); err != nil {
					return nil, err
				}
			}
			return vm.Call(replacement, args)
		},
	}
}
