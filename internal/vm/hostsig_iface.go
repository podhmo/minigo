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
func (v *VM) hostIfaceReqsCover(td *runtime.TypeDef, rt hostbridge.Type, seen hostSigSeen) bool {
	if exact, decided := v.hostNamedIfaceExact(td, rt); decided {
		return exact
	}
	if rt.Kind() == hostbridge.KindInterface {
		// Two interface types in one signature position are identical
		// only when their method sets agree exactly — presence by name
		// is not enough, the signatures themselves must match.
		return v.hostIfaceExactMethods(td, rt, seen)
	}
	// A concrete host type is never identical to an interface type in
	// a signature — except across a facade boundary, where the bound
	// interface (reflect.Type) is intentionally implemented by the
	// facade's concrete type (*RType). The relaxation stays limited to
	// typedefs the host bound rather than source declared: those carry
	// no Spec, while a source-defined interface only ever matches a
	// host interface of the same name, decided above.
	if td.Spec != nil || td.Name == "" {
		return false
	}
	if v.H.IfaceReqs != nil {
		if reqs, err := v.H.IfaceReqs(td); err == nil && reqs != nil {
			if len(reqs) == 0 {
				return rt.Kind() == hostbridge.KindInterface && rt.NumMethod() == 0
			}
			return hostIfaceHasAll(rt, reqs)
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

// ifaceReqName strips the declaring-package qualifier an unexported
// requirement key carries; reflect spells the plain method name.
func ifaceReqName(key string) string {
	if i := strings.LastIndexByte(key, '.'); i >= 0 {
		return key[i+1:]
	}
	return key
}

func hostIfaceHasAll(rt hostbridge.Type, reqs map[string]bool) bool {
	for key := range reqs {
		if _, ok := rt.MethodByName(ifaceReqName(key)); !ok {
			return false
		}
	}
	return true
}
