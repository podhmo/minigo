package vm

import (
	"strings"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
)

// hostIfaceReqsCover checks the interface method set, flattening embedded
// interfaces through the resolver when available. Requirement keys carry
// the declaring package for unexported names; reflect spells the plain
// method name on both interface and concrete types.
func (v *VM) hostIfaceReqsCover(td *runtime.TypeDef, rt hostbridge.Type) bool {
	if exact, decided := v.hostNamedIfaceExact(td, rt); decided {
		return exact
	}
	if v.H.IfaceReqs != nil {
		if reqs, err := v.H.IfaceReqs(td); err == nil && reqs != nil {
			if len(reqs) == 0 {
				return rt.Kind() == hostbridge.KindInterface && rt.NumMethod() == 0
			}
			for key := range reqs {
				name := key
				if i := strings.LastIndexByte(key, '.'); i >= 0 {
					name = key[i+1:]
				}
				if _, ok := rt.MethodByName(name); !ok {
					return false
				}
			}
			return true
		}
	}
	if len(td.MReqs) == 0 {
		return rt.Kind() == hostbridge.KindInterface && rt.NumMethod() == 0
	}
	for _, name := range td.MReqs {
		if _, ok := rt.MethodByName(name); !ok {
			return false
		}
	}
	return true
}
