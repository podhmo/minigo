// Package htmltemplate is the lazy installer for the bound
// "html/template" package (P2-12c).
package htmltemplate

import (
	"fmt"
	"go/ast"
	ht "html/template"

	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
	"github.com/podhmo/minigo/internal/stdlib/texttemplate"
	"github.com/podhmo/minigo/internal/templatefiles"
)

func Install(bind stdlib.Bind, h stdlib.Helpers, paths templatefiles.Paths, funcMap *runtime.TypeDef) {
	// html/template is bound like text/template rather than interpreted:
	// its source walks text/template's parse trees and FuncMap, which the
	// bound text/template does not expose. Script data marshals through
	// hostbridge.GoNative the same way, and the content types (template.HTML, ...)
	// are host scalars so a script value of them skips escaping.
	htmlContent := func(name string, zero any) *runtime.TypeDef {
		return &runtime.TypeDef{Name: "html/template." + name, Kind: runtime.KindNamedBasic, Anon: ast.NewIdent("string"), HostScalar: zero}
	}

	bind("html/template", map[string]runtime.Value{
		"Template": stdlib.HostType("html/template.Template", func() any { return ht.New("") }),
		"New": h.Fnvc("template.New", func(vc runtime.VMCaller, a []any) (any, error) {
			if len(a) != 1 {
				return nil, fmt.Errorf("template.New needs 1 args, got %d", len(a))
			}
			return &runtime.GoValue{V: ht.New(stdlib.Str(a[0])).Funcs(texttemplate.PrintFuncs(vc))}, nil
		}, ht.New),
		"Must":            stdlib.TemplateMust("template.Must", ht.Must),
		"FuncMap":         funcMap, // html/template.FuncMap aliases text/template's
		"ParseFS":         &runtime.GoValue{V: ht.ParseFS},
		"ParseFiles":      &runtime.GoValue{V: templatefiles.Files(paths, ht.ParseFiles)},
		"ParseGlob":       &runtime.GoValue{V: templatefiles.Glob(paths, "html/template", ht.ParseFiles)},
		"Error":           stdlib.HostType("html/template.Error", func() any { return &ht.Error{} }),
		"ErrorCode":       &runtime.TypeDef{Name: "html/template.ErrorCode", Kind: runtime.KindNamedBasic, Anon: ast.NewIdent("int"), HostScalar: ht.OK},
		"OK":              &runtime.GoValue{V: ht.OK},
		"ErrAmbigContext": &runtime.GoValue{V: ht.ErrAmbigContext},
		"ErrBadHTML":      &runtime.GoValue{V: ht.ErrBadHTML},
		"ErrBranchEnd":    &runtime.GoValue{V: ht.ErrBranchEnd},
		"ErrEndContext":   &runtime.GoValue{V: ht.ErrEndContext},
		//lint:ignore SA1019 a script can still name it
		"ErrJSTemplate":        &runtime.GoValue{V: ht.ErrJSTemplate},
		"ErrNoSuchTemplate":    &runtime.GoValue{V: ht.ErrNoSuchTemplate},
		"ErrOutputContext":     &runtime.GoValue{V: ht.ErrOutputContext},
		"ErrPartialCharset":    &runtime.GoValue{V: ht.ErrPartialCharset},
		"ErrPartialEscape":     &runtime.GoValue{V: ht.ErrPartialEscape},
		"ErrPredefinedEscaper": &runtime.GoValue{V: ht.ErrPredefinedEscaper},
		"ErrRangeLoopReentry":  &runtime.GoValue{V: ht.ErrRangeLoopReentry},
		"ErrSlashAmbig":        &runtime.GoValue{V: ht.ErrSlashAmbig},
		"HTML":                 htmlContent("HTML", ht.HTML("")),
		"HTMLAttr":             htmlContent("HTMLAttr", ht.HTMLAttr("")),
		"JS":                   htmlContent("JS", ht.JS("")),
		"JSStr":                htmlContent("JSStr", ht.JSStr("")),
		"CSS":                  htmlContent("CSS", ht.CSS("")),
		"URL":                  htmlContent("URL", ht.URL("")),
		"Srcset":               htmlContent("Srcset", ht.Srcset("")),
		"HTMLEscape":           &runtime.GoValue{V: ht.HTMLEscape},
		"JSEscape":             &runtime.GoValue{V: ht.JSEscape},
		"JSEscaper":            texttemplate.Escaper("template.JSEscaper", ht.JSEscaper),
		"IsTrue":               &runtime.GoValue{V: ht.IsTrue},
		"HTMLEscapeString": h.Fn1("template.HTMLEscapeString", func(a []any) (any, error) {
			return ht.HTMLEscapeString(stdlib.Str(a[0])), nil
		}, ht.HTMLEscapeString),
		"JSEscapeString": h.Fn1("template.JSEscapeString", func(a []any) (any, error) {
			return ht.JSEscapeString(stdlib.Str(a[0])), nil
		}, ht.JSEscapeString),
		"HTMLEscaper":     texttemplate.Escaper("template.HTMLEscaper", ht.HTMLEscaper),
		"URLQueryEscaper": texttemplate.Escaper("template.URLQueryEscaper", ht.URLQueryEscaper),
	})
}
