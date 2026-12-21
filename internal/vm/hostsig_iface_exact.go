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
func (v *VM) hostIfaceExactMethods(td *runtime.TypeDef, rt hostbridge.Type, seen hostSigSeen) bool {
	// Counting and naming come from the flattened requirements: the
	// signature table keys unexported methods under both the plain and
	// the package-qualified spelling (a count there doubles them), and
	// embedded requirements without a declared signature carry no
	// entry at all.
	var reqs map[string]bool
	if v.H.IfaceReqs != nil {
		if r, err := v.H.IfaceReqs(td); err == nil && r != nil {
			reqs = r
		}
	}
	if reqs == nil {
		reqs = make(map[string]bool, len(td.MReqs))
		for _, name := range td.MReqs {
			reqs[name] = true
		}
	}
	if len(reqs) != rt.NumMethod() {
		return false
	}
	var sigs map[string]*runtime.Function
	if v.H.IfaceSigs != nil {
		if s, err := v.H.IfaceSigs(td); err == nil {
			sigs = s
		}
	}
	for key := range reqs {
		name := ifaceReqName(key)
		mt, ok := rt.MethodByName(name)
		if !ok {
			return false
		}
		if key != name {
			// an unexported method's identity is its declaring
			// package: `a.m` and `b.m` are different methods even with
			// the same signature. reflect carries the declaring
			// package path on the method.
			if mt.PkgPath != key[:len(key)-len(name)-1] {
				return false
			}
		}
		fn := sigs[key]
		if fn == nil {
			fn = sigs[name]
		}
		if fn == nil {
			// a requirement without a declared signature — embedded
			// from a host-bound interface — compares by name only.
			continue
		}
		sig, pkg, file, binds := runtime.FuncSigOf(fn)
		if sig == nil {
			continue
		}
		from := &runtime.TypeDef{Pkg: pkg, File: file, Binds: binds}
		if !v.funcTypeFitsHostSeen(from, sig, mt.Type, seen) {
			return false
		}
	}
	return true
}
