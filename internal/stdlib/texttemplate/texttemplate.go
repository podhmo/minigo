// Package texttemplate is the lazy installer for the bound
// "text/template" package (P2-12c).
package texttemplate

import (
	"fmt"
	ht "html/template"
	"reflect"
	stdtemplate "text/template"

	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
	"github.com/podhmo/minigo/internal/templatefiles"
	"github.com/podhmo/minigo/internal/vm"
)

func Install(bind stdlib.Bind, h stdlib.Helpers, paths templatefiles.Paths, funcMap *runtime.TypeDef) {
	// text/template: New/Parse/Must box *stdtemplate.Template — Execute's
	// io.Writer arg adapts `&b` cells via toReflectValue's auto-pointer
	// rule and the data map marshals through hostbridge.GoNative.
	bind("text/template", map[string]runtime.Value{
		"Template": stdlib.HostType("text/template.Template", func() any { return stdtemplate.New("") }),
		"New": h.Fnvc("template.New", func(vc runtime.VMCaller, a []any) (any, error) {
			if len(a) != 1 {
				return nil, fmt.Errorf("template.New needs 1 args, got %d", len(a))
			}
			return &runtime.GoValue{V: stdtemplate.New(stdlib.Str(a[0])).Funcs(PrintFuncs(vc))}, nil
		}, stdtemplate.New),
		"Must":      stdlib.TemplateMust("template.Must", stdtemplate.Must),
		"FuncMap":   funcMap,
		"ExecError": stdlib.HostType("text/template.ExecError", func() any { return stdtemplate.ExecError{} }),
		"ParseGlob": &runtime.GoValue{V: templatefiles.Glob(paths, "template", stdtemplate.ParseFiles)},
		// a boxed host func: the fsys arg marshals through
		// callReflectFunc's fs.FS adaptation, so a script embed.FS (or
		// any script type declaring Open) works as stdtemplate.ParseFS's
		// filesystem.
		"ParseFS":     &runtime.GoValue{V: stdtemplate.ParseFS},
		"ParseFiles":  &runtime.GoValue{V: templatefiles.Files(paths, stdtemplate.ParseFiles)},
		"HTMLEscape":  &runtime.GoValue{V: stdtemplate.HTMLEscape},
		"JSEscape":    &runtime.GoValue{V: stdtemplate.JSEscape},
		"JSEscaper":   Escaper("template.JSEscaper", stdtemplate.JSEscaper),
		"IsTrue":      &runtime.GoValue{V: stdtemplate.IsTrue},
		"HTMLEscaper": Escaper("template.HTMLEscaper", stdtemplate.HTMLEscaper),
		"HTMLEscapeString": h.Fn1("template.HTMLEscapeString", func(a []any) (any, error) {
			return stdtemplate.HTMLEscapeString(stdlib.Str(a[0])), nil
		}, stdtemplate.HTMLEscapeString),
		"JSEscapeString": h.Fn1("template.JSEscapeString", func(a []any) (any, error) {
			return stdtemplate.JSEscapeString(stdlib.Str(a[0])), nil
		}, stdtemplate.JSEscapeString),
		"URLQueryEscaper": Escaper("template.URLQueryEscaper", stdtemplate.URLQueryEscaper),
	})
}

func init() {
	vm.RegisterFuncMapType(reflect.TypeFor[stdtemplate.FuncMap]())
	vm.RegisterFuncMapType(reflect.TypeFor[ht.FuncMap]())
}

// templateFuncMap binds text/template's FuncMap — and html/template's,
// an alias of it in Go — as a script map[string]any; handing it to
// Template.Funcs adapts each func to a host func (see vm.funcMapTypes).
// Each session owns its own typedef (installbound.go: templateFuncMap).
