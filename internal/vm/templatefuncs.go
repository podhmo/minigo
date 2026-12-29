package vm

import (
	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/templatefiles"
)

// templatePrinted is set by the engine's text/template binding: the host
// value that prints, in a template, as the script value x prints in Go.
var templatePrinted func(vc runtime.VMCaller, x runtime.Value) any

// RegisterTemplatePrinter sets how a running text/template or html/template
// prints a script value. Call it from an init func only.
func RegisterTemplatePrinter(f func(vc runtime.VMCaller, x runtime.Value) any) { templatePrinted = f }

// templateHooks are the operations a template that vc runs needs (see
// [hostbridge.Marshal.RunTemplate]).
func templateHooks(vc runtime.VMCaller) hostbridge.TemplateHooks {
	fn := func(x runtime.Value) (hostbridge.Value, error) {
		f, err := funcMapElem(x, callbackContext(vc))
		if err != nil {
			return hostbridge.Value{}, err
		}
		return f.Elem(), nil
	}
	return hostbridge.TemplateHooks{
		Print: func(v hostbridge.Value) (hostbridge.Value, error) {
			x, ok := marshalHost.ScriptOrig(v)
			if ok && templatePrinted != nil {
				return hostbridge.RVOf(templatePrinted(callbackContext(vc), x)), nil
			}
			return v, hostbridge.MethodValue(v)
		},
		Method: func(x runtime.Value, name string) (hostbridge.Value, bool, error) {
			vc := callbackContext(vc)
			set, unsure := vc.MethodSetOf(x)
			if !set[name] && !unsure {
				return hostbridge.Value{}, false, nil
			}
			m, ok := vc.Member(x, name)
			if _, isMethod := m.(*runtime.BoundMethod); !ok || !isMethod {
				return hostbridge.Value{}, false, nil
			}
			f, err := fn(m)
			return f, err == nil, err
		},
		HostMethod: func(recv hostbridge.Value, name string) hostbridge.Value {
			if m := templatefiles.Method(recv, name, vmOf(vc)); m.IsValid() {
				return m
			}
			return recv.MethodByName(name)
		},
		Func: fn,
	}
}

// TemplateOperands maps the arguments a template passes to one of its
// predefined functions: f replaces each one that stands for a script value.
func TemplateOperands(vc runtime.VMCaller, args []any, f func(runtime.VMCaller, runtime.Value) any) []any {
	vc = callbackContext(vc)
	out := make([]any, len(args))
	for i, a := range args {
		out[i] = a
		if x, ok := marshalHost.ScriptOrig(hostbridge.RVOf(a)); ok {
			out[i] = f(vc, x)
		}
	}
	return out
}
