package mtesting

import (
	"fmt"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/stdlib"
	"github.com/podhmo/minigo/internal/runtime"
)

// flagValueString renders a scalar flag cell like the standard flag
// package's Value.String method.
func flagValueString(v runtime.Value) string {
	return fmt.Sprint(hostbridge.GoNative(v))
}

// Var registers a script flag.Value: name -> the impl, kept with its
// VMCaller so flag.Set can call back into it.
func (fs *flagState) varFlag(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 3 {
		return nil, fmt.Errorf("flag.Var: got %d argument(s), want 3", len(args))
	}
	d := &flagDef{name: stdlib.Str(args[1]), usage: flagUsage(args, 2), value: args[0],
		vx: flagValue{vc: vc, v: args[0]}}
	if m, ok := vc.Member(args[0], "String"); ok {
		if ret, err := vc.Call(m, nil); err == nil {
			d.defValue = stdlib.Str(ret)
		}
	}
	if m, ok := vc.Member(args[0], "IsBoolFlag"); ok {
		if ret, err := vc.Call(m, nil); err == nil {
			d.boolFlag, _ = runtime.Unwrap(ret).(bool)
		}
	}
	fs.defs[d.name] = d
	fs.order = append(fs.order, d)
	return runtime.NIL, nil
}

// lookupFacade builds the *flag.Flag descriptor returned by Lookup. The
// facade is allocated lazily because most flags are never inspected.
func (fs *flagState) lookupFacade(d *flagDef) runtime.Value {
	value := d.value
	if d.vx.v == nil {
		value = fs.scalarValueFacade(d)
	}
	return &runtime.Struct{
		Def:    &runtime.TypeDef{Name: "flag.Flag", Kind: runtime.KindStruct, Fields: []string{"Name", "Usage", "Value", "DefValue"}},
		Fields: []runtime.Value{d.name, d.usage, value, d.defValue},
	}
}

// scalarValueFacade adapts a scalar flag's storage cell to the flag.Value
// surface. Set shares the same assignment path as flag.Set so parsing and
// the actual-set bookkeeping stay identical.
func (fs *flagState) scalarValueFacade(d *flagDef) runtime.Value {
	stringFn := flagFn("flag.Value.String", func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
		return flagValueString(d.value), nil
	})
	setFn := flagFn("flag.Value.Set", func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("flag.Value.Set: got %d argument(s), want 1", len(args))
		}
		if err := fs.assign(vc, d, stdlib.Str(args[0])); err != nil {
			return stdlib.ErrVal(err), nil
		}
		return runtime.NIL, nil
	})
	return &runtime.Struct{
		Def:    &runtime.TypeDef{Name: "flag.Value", Kind: runtime.KindStruct, Fields: []string{"String", "Set"}},
		Fields: []runtime.Value{stringFn, setFn},
	}
}
