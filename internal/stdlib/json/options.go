package stdjson

import (
	"encoding/json"
	"fmt"

	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

// optionFuncs are the package's functions that build an Options value.
var optionFuncs = []string{
	"CallMethodsWithLegacySemantics",
	"DefaultOptionsV1",
	"FormatByteArrayAsArray",
	"FormatBytesWithLegacySemantics",
	"FormatDurationAsNano",
	"MatchCaseSensitiveDelimiter",
	"MergeWithLegacySemantics",
	"OmitEmptyWithLegacySemantics",
	"ParseBytesWithLooseRFC4648",
	"ParseTimeWithLooseRFC3339",
	"ReportErrorsWithLegacySemantics",
	"StringifyWithLegacySemantics",
	"UnmarshalArrayFromAnyLength",
}

// withOptions adds Options and the functions that build it to syms. Only
// encoding/json/v2 and jsontext consume an Options, and both run from
// source, so a host value means nothing to them: these members are the
// ones src finds in the source of encoding/json. The first call of one
// also initializes that source, whose init gives v2 the hooks it needs to
// report errors the v1 way.
func withOptions(src func(name string) (runtime.Value, error), syms map[string]runtime.Value) map[string]runtime.Value {
	for _, name := range optionFuncs {
		syms[name] = runtime.NewDeferred(func() runtime.Value {
			fn, err := src(name)
			if err != nil {
				return &runtime.BuiltinFunc{Name: "json." + name, Fn: func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
					return nil, fmt.Errorf("json.%s: %w", name, err)
				}}
			}
			return fn
		})
	}
	syms["Options"] = runtime.NewDeferred(func() runtime.Value {
		td, err := src("Options")
		if err != nil {
			return stdlib.InterfaceType[json.Options]("encoding/json.Options")
		}
		return td
	})
	return syms
}
