package vm

import (
	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
)

// hostNamedIfaceExact decides whether td is exactly the named host
// interface rt: a named interface is identical only to itself, so a
// method-set cover would conflate two distinct interfaces that happen
// to declare the same methods. decided is false when no identity
// channel exists — rt's twin does not resolve (builtins like error, or
// interfaces of packages the engine never loaded) — and the caller
// falls back to the method-set cover as the approximation.
func (v *VM) hostNamedIfaceExact(td *runtime.TypeDef, rt hostbridge.Type) (exact, decided bool) {
	if rt.Kind() != hostbridge.KindInterface || rt.Name() == "" {
		return false, false
	}
	if hostbridge.HostTwinOf(rt, td) {
		return true, true
	}
	if v.H.HostTwin != nil {
		if twin := v.H.HostTwin(rt); twin != nil {
			return v.sameTypedef(twin, td), true
		}
	}
	return false, false
}
