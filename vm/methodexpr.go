package vm

import (
	"fmt"

	"github.com/podhmo/minigo/internal/runtime"
)

// methodExprMayExist reports whether td's static method set can confirm
// name. An unavailable or unsure answer is true so the receiver-aware
// thunk keeps its fallback behavior; only a complete miss is false.
func (v *VM) methodExprMayExist(f *frame, td *runtime.TypeDef, name string, ptr bool) bool {
	if v.H.TypeMethodInfoOf == nil {
		return true
	}
	ms, err := v.H.TypeMethodInfoOf(td, ptr)
	if err != nil || ms == nil || ms.Unsure {
		return true
	}
	key := selKey(selPkg(f), name)
	if _, ok := selGet(ms.Names, key); ok {
		return true
	}
	_, ok := selGet(ms.Ambiguous, key)
	return ok
}

// methodExprThunk builds a T.M/(*T).M method-expression value for a
// method reached through an embedded field or an interface
// requirement: `U.Sum`/`(*U).Sum`/`I.m` compile to a func(recv,
// args...) that re-selects the member on its receiver argument, so
// embedded and interface dispatch run on the concrete value like Go's
// selector lowering.
func (v *VM) methodExprThunk(td *runtime.TypeDef, name string) runtime.Value {
	return &runtime.BuiltinFunc{
		Name:     tdName(td) + "." + name,
		Forwards: true,
		Fn: func(vm runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) == 0 {
				return nil, fmt.Errorf("method expression %s.%s needs a receiver argument", tdName(td), name)
			}
			// `I.M(nil)` dispatches on the receiver's concrete value —
			// a nil interface has none, so the call is a nil-pointer
			// dereference panic in Go, not a lookup failure.
			if _, isNil := args[0].(runtime.Nil); isNil {
				panic(runtime.NilDerefPanic())
			}
			if runtime.IsNilIface(args[0]) {
				panic(runtime.NilDerefPanic())
			}
			m, ok := methodExprMember(vm, args[0], name)
			if !ok {
				return nil, &runtime.UndefinedError{Reason: fmt.Sprintf("type %s has no method %s", tdName(td), name)}
			}
			return vm.Call(m, args[1:])
		},
	}
}

// methodExprDeref adapts a value-receiver method for the (*T).M method
// expression: the receiver argument arrives as *T and binds its
// pointee, `(*S).val(&s)` calling val with s.
func (v *VM) methodExprDeref(td *runtime.TypeDef, m *runtime.Function) runtime.Value {
	return &runtime.BuiltinFunc{
		Name:     tdName(td) + "." + m.Name,
		Forwards: true,
		Fn: func(vm runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) == 0 {
				return nil, fmt.Errorf("method expression %s.%s needs a receiver argument", tdName(td), m.Name)
			}
			recv, ok := runtime.Deref(args[0])
			if !ok {
				return nil, fmt.Errorf("cannot use %T as %s receiver in method expression", args[0], tdName(td))
			}
			return vm.Call(m, append([]runtime.Value{recv}, args[1:]...))
		},
	}
}
