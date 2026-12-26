package stdjson

import (
	"encoding/json"
	"fmt"
	"go/ast"

	"github.com/podhmo/minigo/internal/runtime"
)

// SourceMembers reaches the Go source of encoding/json from its binding.
type SourceMembers struct {
	// Member returns a function or type the source declares.
	Member func(name string) (runtime.Value, error)
	// Declare returns the methods that the Go file src declares, which
	// may refer to scope by name.
	Declare func(src string, scope map[string]runtime.Value) map[string]*runtime.Function
}

// numberMethods declares the methods encoding/json/v2 looks for. v2 and
// jsontext run from source, so the host's own methods, which take a host
// *jsontext.Encoder, are of no use to them.
const numberMethods = `package json

import "encoding/json/jsontext"

func (n Number) MarshalJSONTo(enc *jsontext.Encoder) error { return marshalNumber(n, enc) }

func (n *Number) UnmarshalJSONFrom(dec *jsontext.Decoder) error { return unmarshalNumber(n, dec) }
`

// numberType is the bound Number: a host json.Number whose v2 methods run
// the source of encoding/json.
func numberType(src SourceMembers) *runtime.TypeDef {
	td := &runtime.TypeDef{Name: "encoding/json.Number", Kind: runtime.KindNamedBasic, Anon: ast.NewIdent("string"), HostNew: func() any { return json.Number("") }}
	// call runs a method of the source's Number on a copy of n and
	// returns the copy's value after the call.
	call := func(v runtime.VMCaller, name string, n, arg runtime.Value) (after, result runtime.Value, err error) {
		t, err := src.Member("Number")
		if err != nil {
			return nil, nil, fmt.Errorf("json.Number.%s: %w", name, err)
		}
		std := t.(*runtime.TypeDef)
		s, _ := jsonNumberText(n)
		cell := &runtime.Cell{Elem: runtime.Tag(std, s), Typ: std}
		m, ok := v.Member(cell, name)
		if !ok {
			return nil, nil, fmt.Errorf("json.Number.%s: no such method in the source", name)
		}
		result, err = v.Call(m, []runtime.Value{arg})
		return cell.Value(), result, err
	}
	td.Methods = src.Declare(numberMethods, map[string]runtime.Value{
		"Number": td,
		"marshalNumber": &runtime.BuiltinFunc{Name: "json.Number.MarshalJSONTo", Fn: func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			_, r, err := call(v, "MarshalJSONTo", args[0], args[1])
			return r, err
		}},
		"unmarshalNumber": &runtime.BuiltinFunc{Name: "json.Number.UnmarshalJSONFrom", Fn: func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			n, ok := runtime.Deref(args[0])
			if !ok {
				panic(runtime.NilDerefPanic())
			}
			after, r, err := call(v, "UnmarshalJSONFrom", n, args[1])
			if err != nil {
				return nil, err
			}
			s, _ := jsonNumberText(after)
			runtime.SetRef(args[0], runtime.Tag(td, s))
			return r, nil
		}},
	})
	return td
}

// jsonNumberText returns the text of a Number, bound or from source.
func jsonNumberText(n runtime.Value) (string, bool) {
	switch x := runtime.Unwrap(n).(type) {
	case string:
		return x, true
	case json.Number:
		return string(x), true
	case *runtime.GoValue:
		switch x := x.V.(type) {
		case json.Number:
			return string(x), true
		case *json.Number:
			return string(*x), true
		}
	}
	return "", false
}
