package csv

import (
	"encoding/csv"

	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
	stdio "github.com/podhmo/minigo/internal/stdlib/io"
)

// Install binds encoding/csv: NewReader/NewWriter box the real host
// *csv.Reader/*csv.Writer so Read/ReadAll and field tuning
// (Comma/FieldsPerRecord via host field writes) work.
func Install(bind stdlib.Bind, h stdlib.Helpers, ad *stdio.Adapters) {
	bind("encoding/csv", map[string]runtime.Value{
		"NewReader": h.FnvcRaw("csv.NewReader", 1, func(vc runtime.VMCaller, _ []any, raw []runtime.Value) (any, error) {
			r, err := ad.AsReaderVM(vc, raw[0])
			if err != nil {
				return nil, err
			}
			return &runtime.GoValue{V: csv.NewReader(r)}, nil
		}, csv.NewReader),
		"NewWriter": h.FnvcRaw("csv.NewWriter", 1, func(vc runtime.VMCaller, _ []any, raw []runtime.Value) (any, error) {
			w, err := ad.AsWriterVM(vc, raw[0])
			if err != nil {
				return nil, err
			}
			return &runtime.GoValue{V: csv.NewWriter(w)}, nil
		}, csv.NewWriter),
	})
}
