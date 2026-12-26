package stdjson

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

// jsonDom is one decoded JSON value plus the input byte span it was
// read from. Objects keep their members in input order (jsonMember
// pairs) so duplicate keys each decode in turn like gc, and a nested
// UnmarshalJSON receives the ORIGINAL literal — whitespace, number
// spelling, duplicate keys — instead of a re-encoded DOM, matching
// gc's indirect() which hands the method the input span.
type jsonDom struct {
	raw []byte
	// pos is the value's stream ordinal: the member pair or element
	// event that introduced it, counting preorder like gc's streaming
	// decoder (0 is the first pair). A synthesized node keeps -1.
	pos int
	// start and end delimit the value in the caller's input.
	start, end int64
	val        any // nil (null), bool, string, json.Number, []jsonMember, []*jsonDom
}

// jsonMember is one `"k": v` pair of a DOM object, in input order.
type jsonMember struct {
	key    string
	keyEnd int64 // input offset after the key
	node   *jsonDom
}

// domVal unwraps a node's decoded value; a nil node (a synthesized
// "no value" position) unwraps to nil like the null literal.
func domVal(n *jsonDom) any {
	if n == nil {
		return nil
	}
	return n.val
}

// jsonDomParse reads data into the span-carrying DOM. The outer
// Unmarshal-into-RawMessage is gc's checkValid pass: a syntax error
// reports before any UnmarshalJSON dispatch.
func jsonDomParse(data []byte) (*jsonDom, error) {
	var raw json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	n := 0
	// raw starts at the value, past any leading whitespace.
	base := int64(len(data) - len(bytes.TrimLeft(data, " \t\r\n")))
	return jsonDomScan(d, raw, base, &n)
}

// jsonDomScan consumes one value off the shared decoder and wraps it
// in a node whose raw is the value's own slice of buf — every node
// aliases the input buffer, so a deep document costs its input size,
// not a copy per level. Token/Decode mixing is the host decoder's
// business: members and elements read via the token stream, numbers
// arrive as json.Number so scalar conversion sees the literal itself.
func jsonDomScan(d *json.Decoder, buf []byte, base int64, npos *int) (*jsonDom, error) {
	// the value's span starts at its first byte: after an object key
	// the offset sits on ':', after an array element it sits on ','
	// — skip the separator and any whitespace.
	start := d.InputOffset()
	for start < int64(len(buf)) && (buf[start] == ':' || buf[start] == ',' || buf[start] == ' ' || buf[start] == '\t' || buf[start] == '\n' || buf[start] == '\r') {
		start++
	}
	n := &jsonDom{pos: -1}
	t, err := d.Token()
	if err != nil {
		return nil, err
	}
	if dm, ok := t.(json.Delim); ok {
		if dm == '{' {
			var ms []jsonMember
			for d.More() {
				kt, err := d.Token()
				if err != nil {
					return nil, err
				}
				keyEnd := base + d.InputOffset()
				ord := *npos
				*npos++
				cn, err := jsonDomScan(d, buf, base, npos)
				if err != nil {
					return nil, err
				}
				cn.pos = ord
				ms = append(ms, jsonMember{key: kt.(string), keyEnd: keyEnd, node: cn})
			}
			if _, err := d.Token(); err != nil {
				return nil, err
			}
			n.val = ms
		} else {
			var a []*jsonDom
			for d.More() {
				ord := *npos
				*npos++
				cn, err := jsonDomScan(d, buf, base, npos)
				if err != nil {
					return nil, err
				}
				cn.pos = ord
				a = append(a, cn)
			}
			if _, err := d.Token(); err != nil {
				return nil, err
			}
			n.val = a
		}
	} else {
		// scalars arrive as bool/string/json.Number; the null literal
		// arrives as nil.
		n.val = t
	}
	end := d.InputOffset()
	n.start, n.end = base+start, base+end
	if start < end && end <= int64(len(buf)) {
		n.raw = buf[start:end]
	} else {
		n.raw = buf
	}
	return n, nil
}

// jsonDomDeep unwraps the DOM into the plain tree `any` targets keep:
// members collapse last-wins into a map like gc's untyped decode, and
// json.Number stays only when the caller asked for UseNumber. Without
// UseNumber a literal float64 cannot hold (1e309) fails the decode
// like gc's literalStore, not silently stringifies.
func jsonDomDeep(n *jsonDom, ectx *jsonErrCtx) any {
	if n == nil {
		return nil
	}
	switch x := n.val.(type) {
	case []jsonMember:
		out := newAnyMap()
		for _, m := range x {
			out.Insert(m.key, stdlib.ScriptVal(jsonDomDeep(m.node, ectx)))
		}
		return out
	case []*jsonDom:
		out := make([]any, len(x))
		for i, c := range x {
			out[i] = jsonDomDeep(c, ectx)
		}
		return out
	case json.Number:
		if ectx.keepNum != nil {
			return runtime.Tag(ectx.keepNum, x)
		}
		f, err := x.Float64()
		if err != nil {
			if ectx != nil {
				ectx.failErr(fmt.Errorf("json: cannot unmarshal number %s into Go value of type float64", x.String()))
			}
			// gc still stores the strconv result (±Inf on range
			// errors) alongside the recorded error.
			return f
		}
		return f
	default:
		return x
	}
}

// newAnyMap makes the map[string]any that an object decodes to in an any.
func newAnyMap() *runtime.Map {
	return runtime.NewMap(hostbridge.HostMapTypOf(reflect.TypeFor[map[string]any]()), false)
}
