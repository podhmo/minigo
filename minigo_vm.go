package minigo

import (
	"github.com/podhmo/minigo/internal/compile"
	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/vm"
)

func (e *Engine) newVM() *vm.VM {
	return &vm.VM{H: vm.Hooks{
		Prof:              e.prof.vmProfiler(),
		Builtin:           e.builtins.Get,
		BuiltinNames:      e.builtins.Names,
		Materialize:       e.materialize,
		CompileExpr:       e.compileExpr,
		ConstEval:         compile.ConstExprValue,
		CompileScopedExpr: e.compileScopedExpr,
		Special: func(id runtime.SymbolID) (runtime.SpecialFunc, bool) {
			e.mu.Lock()
			defer e.mu.Unlock()
			h, ok := e.specials.Lookup(id)
			return h, ok
		},
		MethodsOf:        e.td.MethodsOfValue,
		MethodSetOf:      e.td.MethodSetOfValue,
		IfaceReqs:        e.td.IfaceReqs,
		IfaceSigs:        e.td.IfaceSigReqs,
		MethodFuncsOf:    e.td.MethodFuncsOfValue,
		MethodInfoOf:     e.td.MethodInfoOfValue,
		TypeMethodFuncs:  e.td.MethodSet,
		TypeMethodInfoOf: e.td.TypeMethodInfoU,
		SigMemo:          &e.sigMemo,

		ElemOf:           e.td.ElemOf,
		TypeMethods:      e.td.TypeMethods,
		Underlying:       e.td.Underlying,
		AliasOf:          e.td.AliasOf,
		FieldTypes:       e.td.FieldTypes,
		ResolveType:      e.td.ResolveTypeRef,
		FieldPath:        e.fieldPath,
		InternTypedef:    e.internTypedef,
		TypeIDOf:         e.typeIDOf,
		DeferredType:     e.td.DeferredTypeOf,
		DeferredConst:    e.td.ConstExprOf,
		DeferredValueTyp: e.td.ValueTypOf,
		HostTwin:         e.hostTwin,
		Linkname:         e.linknameTarget,
		HostErr:          hostbridge.HostErrOf,
		CwdAbs:           e.cwdAbs,
		TracebackAbs:     e.tracebackAbs,
		TracebackMode:    e.traceMode,
	}}
}
