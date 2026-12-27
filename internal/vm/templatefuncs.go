package vm

import (
	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
)

// templatePrinted is set by the engine's text/template binding: the host
// value that prints, in a template, as the script value x prints in Go.
var templatePrinted func(vc runtime.VMCaller, x runtime.Value) any

// RegisterTemplatePrinter sets how a running text/template or html/template
// prints a script value. Call it from an init func only.
func RegisterTemplatePrinter(f func(vc runtime.VMCaller, x runtime.Value) any) { templatePrinted = f }

// templatePrint is the function that ends every printing pipeline of a
// template vc runs (see [hostbridge.Marshal.RunTemplate]).
func templatePrint(vc runtime.VMCaller) func(hostbridge.Value) hostbridge.Value {
	return func(v hostbridge.Value) hostbridge.Value {
		if x, ok := marshalHost.ScriptOrig(v); ok && templatePrinted != nil {
			return hostbridge.RVOf(templatePrinted(callbackContext(vc), x))
		}
		return v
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
