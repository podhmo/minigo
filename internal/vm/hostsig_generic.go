package vm

import (
	"strings"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
)

type hostSigPair struct {
	source string
	host   hostbridge.Type
}

type hostSigSeen map[hostSigPair]bool

// hostGenericInstName spells the instantiated reflect Name implied by the
// source instantiation's binds. Only package-free scalars and package-level
// named type arguments are spellable here; anything else reports ok=false
// so the structural compare can decide whether it has enough information.
func (v *VM) hostGenericInstName(rt hostbridge.Type, td *runtime.TypeDef) (string, bool) {
	if rt == nil || td == nil || len(td.OuterArgs) > 0 {
		return "", false
	}
	args, ok := v.hostSimpleTypeArgNames(td)
	if !ok {
		return "", false
	}
	name := rt.Name()
	i := strings.IndexByte(name, '[')
	if i <= 0 {
		return "", false
	}
	return name[:i] + "[" + strings.Join(args, ",") + "]", true
}

func (v *VM) hostSimpleTypeArgNames(td *runtime.TypeDef) ([]string, bool) {
	_, own := runtime.InstArgs(td)
	if len(own) == 0 {
		return nil, false
	}
	args := make([]string, 0, len(own))
	for _, a := range own {
		if !a.Bound {
			return nil, false
		}
		s, ok := v.hostSimpleTypeArgName(a.Value)
		if !ok {
			return nil, false
		}
		args = append(args, s)
	}
	return args, true
}
