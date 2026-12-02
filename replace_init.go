package minigo

import "github.com/podhmo/minigo/runtime"

// sourceReplacementInitWrapper restores the initialization guarantee around
// a pre-seeded replacement. The replacement sits in Globals before the
// package initializes, so member lookup would otherwise return it through
// the lazy early path. The first call completes the target package's
// initialization on the calling VM, then forwards to the replacement.
// EnsureReadyRun is owner-aware: a call reached from the package's own
// initializer proceeds instead of deadlocking initOnce.
func sourceReplacementInitWrapper(p *runtime.Package, name string, replacement runtime.Value) runtime.Value {
	return &runtime.BuiltinFunc{
		Name:     p.Path + "." + name,
		Forwards: true,
		Fn: func(vm runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if p.Index != nil && !p.LazyInit {
				if err := p.EnsureReadyRun(func(fn *runtime.Function) error {
					_, err := vm.Call(fn, nil)
					return err
				}); err != nil {
					return nil, err
				}
			}
			return vm.Call(replacement, args)
		},
	}
}
