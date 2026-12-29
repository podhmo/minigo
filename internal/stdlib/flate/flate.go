// Package flate binds compress/flate to the host implementation. The
// packages above it (compress/gzip, compress/zlib, archive/zip) stay
// interpreted and call it through its public API.
package flate

import (
	"compress/flate"
	"fmt"
	"go/ast"
	"io"
	"reflect"

	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
	stdio "github.com/podhmo/minigo/internal/stdlib/io"
)

// Install binds compress/flate: the table is generated, except for the
// types that the generator cannot express and for the constructors, which
// adapt a script io.Reader or io.Writer.
func Install(bind stdlib.Bind, h stdlib.Helpers, ad *stdio.Adapters) {
	tbl := compressFlateGenEntries()
	tbl["Reader"] = stdlib.InterfaceType[flate.Reader]("compress/flate.Reader")
	tbl["Resetter"] = stdlib.InterfaceType[flate.Resetter]("compress/flate.Resetter")
	tbl["CorruptInputError"] = &runtime.TypeDef{Name: "compress/flate.CorruptInputError", Kind: runtime.KindNamedBasic,
		Anon: ast.NewIdent("int64"), HostScalar: flate.CorruptInputError(0)}
	tbl["InternalError"] = &runtime.TypeDef{Name: "compress/flate.InternalError", Kind: runtime.KindNamedBasic,
		Anon: ast.NewIdent("string"), HostScalar: flate.InternalError("")}
	tbl["NewReader"] = h.FnvcRaw("flate.NewReader", 1, func(vc runtime.VMCaller, _ []any, raw []runtime.Value) (any, error) {
		r, err := ad.AsByteSourceVM(vc, raw[0])
		if err != nil {
			return nil, fmt.Errorf("flate.NewReader: %w", err)
		}
		return &runtime.GoValue{V: &decompressor{flate.NewReader(r), ad}}, nil
	}, flate.NewReader)
	tbl["NewReaderDict"] = h.FnvcRaw("flate.NewReaderDict", 2, func(vc runtime.VMCaller, a []any, raw []runtime.Value) (any, error) {
		r, err := ad.AsByteSourceVM(vc, raw[0])
		if err != nil {
			return nil, fmt.Errorf("flate.NewReaderDict: %w", err)
		}
		return &runtime.GoValue{V: &decompressor{flate.NewReaderDict(r, stdlib.ByteSlice(a[1])), ad}}, nil
	}, flate.NewReaderDict)
	tbl["NewWriter"] = h.FnvcRaw("flate.NewWriter", 2, func(vc runtime.VMCaller, a []any, raw []runtime.Value) (any, error) {
		w, err := sinkOf(ad, vc, raw[0])
		if err != nil {
			return nil, fmt.Errorf("flate.NewWriter: %w", err)
		}
		return writerResult(flate.NewWriter(w, stdlib.IntOf(a[1])))
	}, flate.NewWriter)
	tbl["NewWriterDict"] = h.FnvcRaw("flate.NewWriterDict", 3, func(vc runtime.VMCaller, a []any, raw []runtime.Value) (any, error) {
		w, err := sinkOf(ad, vc, raw[0])
		if err != nil {
			return nil, fmt.Errorf("flate.NewWriterDict: %w", err)
		}
		return writerResult(flate.NewWriterDict(w, stdlib.IntOf(a[1]), stdlib.ByteSlice(a[2])))
	}, flate.NewWriterDict)
	bind("compress/flate", tbl)
}

// sinkOf adapts the writer of a constructor. A pool commonly creates its
// writers over nil and calls Reset before the first use.
func sinkOf(ad *stdio.Adapters, vc runtime.VMCaller, v runtime.Value) (io.Writer, error) {
	if v == nil || v == runtime.NIL || runtime.IsNilIface(v) {
		return nil, nil
	}
	return ad.AsWriterVM(vc, v)
}

func writerResult(w *flate.Writer, err error) (any, error) {
	return &runtime.Tuple{Elems: []runtime.Value{stdlib.ScriptVal(w), stdlib.ErrVal(err)}}, nil
}

var decompressorType = reflect.TypeOf(flate.NewReader(nil))

// decompressor is the reader that NewReader and NewReaderDict return. It
// exists for Reset, which must adapt its reader like they do.
type decompressor struct {
	io.ReadCloser
	ad *stdio.Adapters
}

// APIType makes %T print the type of the host's reader.
func (*decompressor) APIType() reflect.Type { return decompressorType }

// Reset implements [flate.Resetter] for a call from host code.
func (d *decompressor) Reset(r io.Reader, dict []byte) error {
	return d.ReadCloser.(flate.Resetter).Reset(r, dict)
}

// ScriptMethod implements [runtime.ScriptMethoder].
func (d *decompressor) ScriptMethod(name string) (func(runtime.VMCaller, []runtime.Value) (runtime.Value, error), bool) {
	if name != "Reset" {
		return nil, false
	}
	return func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("Reset needs 2 args, got %d", len(args))
		}
		r, err := d.ad.AsByteSourceVM(vc, args[0])
		if err != nil {
			return nil, fmt.Errorf("Reset: %w", err)
		}
		dict := runtime.Unwrap(args[1])
		if g, ok := dict.(*runtime.GoValue); ok {
			dict = g.V // a host's byte slice type, like json.RawMessage
		}
		return stdlib.ErrVal(d.Reset(r, stdlib.ByteSlice(dict))), nil
	}, true
}
