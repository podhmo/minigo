package texttemplate

import (
	"encoding/json"
	"fmt"
	stdtemplate "text/template"

	"github.com/podhmo/minigo/internal/runtime"
	stdfmt "github.com/podhmo/minigo/internal/stdlib/fmt"
	stdjson "github.com/podhmo/minigo/internal/stdlib/json"
	"github.com/podhmo/minigo/internal/vm"
)

func init() { vm.RegisterTemplatePrinter(printed) }

// printed is what `{{x}}` writes. A template prints what a pointer points
// to, unless the pointer has a String or Error method.
func printed(vc runtime.VMCaller, x runtime.Value) any {
	p := &printedValue{vc: vc, x: x}
	if v, ok := runtime.Deref(x); ok && !runtime.HasIfaceMethod(vc, x, "Error") && !runtime.HasIfaceMethod(vc, x, "String") {
		x = v
	}
	p.text = fmt.Sprint(stdfmt.Operand(vc, x))
	return p
}

// printedValue is text to a template and, in a script element of an HTML
// one, a value to encode as JSON.
type printedValue struct {
	vc   runtime.VMCaller
	x    runtime.Value
	text string
}

func (p *printedValue) String() string { return p.text }

func (p *printedValue) MarshalJSON() ([]byte, error) {
	if !runtime.HasIfaceMethod(p.vc, p.x, "MarshalJSON") && runtime.HasIfaceMethod(p.vc, p.x, "String") {
		return json.Marshal(p.text) // as html/template does for a Stringer
	}
	return stdjson.MarshalScript(p.vc, p.x)
}

var _ json.Marshaler = (*printedValue)(nil)

// PrintFuncs are the predefined template functions that format their
// arguments, made to see script values. A script's own Funcs, called later,
// replaces them as it replaces the predefined ones.
func PrintFuncs(vc runtime.VMCaller) stdtemplate.FuncMap {
	operands := func(args []any) []any { return vm.TemplateOperands(vc, args, operand) }
	text := func(args []any) []any { return vm.TemplateOperands(vc, args, printed) }
	return stdtemplate.FuncMap{
		"print":    func(args ...any) string { return fmt.Sprint(operands(args)...) },
		"println":  func(args ...any) string { return fmt.Sprintln(operands(args)...) },
		"html":     func(args ...any) string { return stdtemplate.HTMLEscaper(text(args)...) },
		"js":       func(args ...any) string { return stdtemplate.JSEscaper(text(args)...) },
		"urlquery": func(args ...any) string { return stdtemplate.URLQueryEscaper(text(args)...) },
		"printf": func(format string, args ...any) string {
			return stdfmt.Sprintf(vc, format, vm.TemplateOperands(vc, args, original))
		},
	}
}

// Escaper binds one of the package's escaping functions, which format their
// arguments like Print.
func Escaper(name string, escape func(args ...any) string) *runtime.BuiltinFunc {
	return &runtime.BuiltinFunc{Name: name, Target: escape, Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		texts := make([]any, len(args))
		for i, a := range args {
			// Print puts no space beside a string, and spells a nil in a way
			// of its own here.
			switch s := runtime.Unwrap(a).(type) {
			case string:
				texts[i] = s
			case runtime.Nil:
			case *runtime.IfaceNil:
				if runtime.BoxedNilTyp(s) != nil {
					texts[i] = printed(vc, a)
				}
			default:
				texts[i] = printed(vc, a)
			}
		}
		return escape(texts...), nil
	}}
}

func operand(vc runtime.VMCaller, x runtime.Value) any { return stdfmt.Operand(vc, x) }
func original(_ runtime.VMCaller, x runtime.Value) any { return x }
