package vm

import (
	"strings"

	"github.com/podhmo/minigo/internal/bytecode"
	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
)

// keepTyp answers OpKeepTyp: the named type x's variable is declared with,
// or nil when x carries no named container type or the bind may be
// interface-typed (such a variable holds any type later).
func (v *VM) keepTyp(f *frame, x runtime.Value, ins bytecode.Instruction) *runtime.TypeDef {
	td := v.namedContainerTyp(x)
	if td == nil {
		return nil
	}
	if ins.C > 0 {
		name := f.ch.Consts[ins.C-1].(string)
		if td.Name[strings.LastIndexByte(td.Name, '.')+1:] != name {
			return nil
		}
	}
	if ins.B > 0 && !v.concreteResult(f.callee, int(ins.B)-1) {
		return nil
	}
	return td
}

// namedContainerTyp is x's type when that is a named one an unnamed value
// assigns to without a conversion; nil for any other value.
func (v *VM) namedContainerTyp(x runtime.Value) *runtime.TypeDef {
	td := declaredTag(x)
	var host hostbridge.Type
	if gv, ok := x.(*runtime.GoValue); ok {
		host = hostbridge.TypeOf(gv.V)
	} else if td != nil && td.HostNew == nil {
		host = td.HostIdent // a nil net.IP names its type only
	}
	if host != nil {
		// a host func or struct keeps the loose store rules: the type made
		// up for it here is not the one its package binds
		if k := host.Kind(); host.Name() == "" || k != hostbridge.KindSlice && k != hostbridge.KindMap {
			return nil
		}
		td = v.hostTypedefOf(host)
	}
	if td == nil {
		return nil
	}
	switch runtime.NilKind(v.peelNamed(td)) {
	case runtime.KindSlice, runtime.KindMap, runtime.KindChan, runtime.KindFunc, runtime.KindStruct:
		return td
	}
	return nil
}

// concreteResult reports whether the signature of fn declares result i with
// a type that is known and no interface.
func (v *VM) concreteResult(fn runtime.Value, i int) bool {
	fn = runtime.Unwrap(fn)
	if b, ok := fn.(*runtime.BuiltinFunc); ok {
		var ft hostbridge.Type
		if b.Method != nil {
			ft = b.Method.Type
		} else {
			ft = hostbridge.TypeOf(b.Target)
		}
		return ft != nil && ft.Kind() == hostbridge.KindFunc && i < ft.NumOut() &&
			ft.Out(i).Kind() != hostbridge.KindInterface
	}
	sig, pkg, file, binds := runtime.FuncSigOf(fn)
	if sig == nil {
		return false
	}
	results := sigExprs(sig.Results)
	if i >= len(results) {
		return false
	}
	td, err := v.H.ResolveType(&runtime.TypeDef{Pkg: pkg, File: file, Binds: binds}, results[i])
	if err != nil || td == nil {
		return false
	}
	return v.peelNamed(td).Kind != runtime.KindInterface
}
