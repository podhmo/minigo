package vm

import "github.com/podhmo/minigo/runtime"

// methodExprNameMissing reports whether td's static method set proves
// name absent. Embedded method expressions otherwise defer lookup until
// invocation, where selecting through a nil embedded receiver can mask
// the compile-time missing-method answer with a nil dereference.
func (v *VM) methodExprNameMissing(td *runtime.TypeDef, ptr bool, name string) bool {
	if v.H.TypeMethodInfoOf == nil {
		return false
	}
	ms, err := v.H.TypeMethodInfoOf(td, ptr)
	if err != nil || ms == nil || ms.Unsure {
		return false
	}
	if ms.Names[name] {
		return false
	}
	if _, ambiguous := ms.Ambiguous[name]; ambiguous {
		return false
	}
	return true
}

// methodExprThunkChecked classifies a missing promoted method before
// returning the deferred receiver-dispatch thunk. exprTD spells the
// method-expression type in the diagnostic; setTD is the typedef whose
// static method set answers existence.
func (v *VM) methodExprThunkChecked(f *frame, exprTD, setTD *runtime.TypeDef, ptr bool, name string) runtime.Value {
	if v.methodExprNameMissing(setTD, ptr, name) {
		f.trapCode(runtime.TrapCodeUndefined, "type %s has no method %s", tdName(exprTD), name)
	}
	return v.methodExprThunk(exprTD, name)
}
