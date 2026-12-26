package stdjson

import (
	"encoding/json"
	"fmt"
	"io"
	"reflect"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

// jsonDecoder backs the bound encoding/json.Decoder: the host decoder
// walks the buffered input while the script-arg Decode shapes one value
// through jsonInject, like json.Unmarshal's two-arg form. Decoding into
// a RawMessage captures the value's own byte span, which the DOM keeps
// per node so a nested UnmarshalJSON sees the original literal — and a
// Token+Decode mix lands on the host decoder's own mid-stream rules.
// The other members forward.
type jsonDecoder struct {
	dec *json.Decoder
	// number is the type of json.Number as scripts see it.
	number *runtime.TypeDef
	// num/strict mirror the UseNumber and DisallowUnknownFields
	// flags: they only steer how jsonInject shapes the DOM.
	num    bool
	strict bool
}

// ScriptMethod routes Decode around the reflect call so the target's
// script pointer stays raw (runtime.ScriptMethoder).
func (d *jsonDecoder) ScriptMethod(name string) (func(runtime.VMCaller, []runtime.Value) (runtime.Value, error), bool) {
	switch name {
	case "Decode":
	case "Token":
		return d.token, true
	default:
		return nil, false
	}
	return func(v runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("json.Decoder.Decode needs 1 arg, got %d", len(args))
		}
		if _, ok := runtime.Deref(args[0]); !ok {
			return stdlib.ErrVal(jsonInvalidTarget(v, args[0])), nil
		}
		var raw json.RawMessage
		if err := d.dec.Decode(&raw); err != nil {
			return stdlib.ErrVal(err), nil
		}
		// the DOM is built with UseNumber semantics so jsonScalar
		// parses each number literal itself — the caller's UseNumber
		// only decides whether `any` targets keep json.Number.
		node, err := jsonDomParse(raw)
		if err != nil {
			return stdlib.ErrVal(err), nil
		}
		flags := jsonDecFlags{Strict: d.strict}
		if d.num {
			flags.Number = d.number
		}
		return jsonInject(v, raw, node, args[0], flags)
	}, true
}

// token is Token for a script: a json.Number carries the type that the
// script names, with the methods declared on it.
func (d *jsonDecoder) token(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("json.Decoder.Token needs 0 args, got %d", len(args))
	}
	t, err := d.dec.Token()
	var tok runtime.Value = runtime.NIL
	switch t := t.(type) {
	case nil:
	case json.Number:
		tok = runtime.Tag(d.number, t)
	default:
		tok = hostbridge.GoValueOf(reflect.ValueOf(t))
	}
	return &runtime.Tuple{Elems: []runtime.Value{tok, stdlib.ErrVal(err)}}, nil
}

// Decode serves host callers holding the boxed decoder with a native
// target; script calls take the raw-arg path (ScriptMethod).
func (d *jsonDecoder) Decode(v any) error {
	return d.dec.Decode(v)
}

func (d *jsonDecoder) UseNumber()                 { d.dec.UseNumber(); d.num = true }
func (d *jsonDecoder) DisallowUnknownFields()     { d.dec.DisallowUnknownFields(); d.strict = true }
func (d *jsonDecoder) More() bool                 { return d.dec.More() }
func (d *jsonDecoder) Buffered() io.Reader        { return d.dec.Buffered() }
func (d *jsonDecoder) InputOffset() int64         { return d.dec.InputOffset() }
func (d *jsonDecoder) Token() (json.Token, error) { return d.dec.Token() }
