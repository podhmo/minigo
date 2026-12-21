package vm

import (
	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
)

// hostIfaceExactMethods compares an interface typedef against a host
// interface type by exact method-set identity: same count, same names,
// and recursively identical signatures. Unresolvable requirement sets
// fall back to counting and naming, the closest spelling-level
// approximation.
func (v *VM) hostIfaceExactMethods(td *runtime.TypeDef, rt hostbridge.Type) bool {
	if v.H.IfaceSigs != nil {
		if sigs, err := v.H.IfaceSigs(td); err == nil && sigs != nil {
			if len(sigs) != rt.NumMethod() {
				return false
			}
			for key, fn := range sigs {
				mt, ok := rt.MethodByName(ifaceReqName(key))
				if !ok {
					return false
				}
				sig, pkg, file, binds := runtime.FuncSigOf(fn)
				if sig == nil {
					continue
				}
				from := &runtime.TypeDef{Pkg: pkg, File: file, Binds: binds}
				if !v.funcTypeFitsHostSeen(from, sig, mt.Type, hostSigSeen{}) {
					return false
				}
			}
			return true
		}
	}
	reqs := td.MReqs
	if v.H.IfaceReqs != nil {
		if r, err := v.H.IfaceReqs(td); err == nil && r != nil {
			if len(r) != rt.NumMethod() {
				return false
			}
			return hostIfaceHasAll(rt, r)
		}
	}
	if len(reqs) != rt.NumMethod() {
		return false
	}
	for _, name := range reqs {
		if _, ok := rt.MethodByName(name); !ok {
			return false
		}
	}
	return true
}
