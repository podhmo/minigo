package stdlib

import (
	"fmt"
	"unicode/utf8"

	"github.com/podhmo/minigo/internal/runtime"
)

// The scanners below are the innermost loops of encoding/json/jsontext, which
// runs from source: interpreted, they cost about a microsecond per input byte.

// jsonConsumeWhitespace is jsonwire.ConsumeWhitespace(b []byte) int: the
// length of the JSON whitespace b starts with.
func jsonConsumeWhitespace(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	b, err := jsonInput("ConsumeWhitespace", args)
	if err != nil {
		return nil, err
	}
	n := 0
	for ; n < b.len; n++ {
		if c := b.at(n); c != ' ' && c != '\t' && c != '\r' && c != '\n' {
			break
		}
	}
	return int64(n), nil
}

// jsonConsumeSimpleString is jsonwire.ConsumeSimpleString(b []byte) int: the
// length of the JSON string b starts with, or 0 if the string is not complete
// or has a byte that is not ASCII or that some option escapes.
func jsonConsumeSimpleString(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	b, err := jsonInput("ConsumeSimpleString", args)
	if err != nil {
		return nil, err
	}
	if b.len == 0 || b.at(0) != '"' {
		return int64(0), nil
	}
	for i := 1; i < b.len; i++ {
		switch c := b.at(i); {
		case c == '"':
			return int64(i + 1), nil
		case c < ' ' || c >= utf8.RuneSelf || c == '\\' || c == '<' || c == '>' || c == '&':
			return int64(0), nil
		}
	}
	return int64(0), nil
}

// jsonBytes reads a []byte argument in place: the decoder passes all of its
// unread input to every scan, so a copy would make decoding quadratic.
type jsonBytes struct {
	bytes []byte         // the compact backing, or
	elems *runtime.Slice // a slice with one Value per byte
	len   int
}

func (b jsonBytes) at(i int) byte {
	if b.elems != nil {
		return byte(wordOf(b.elems.Elem(int64(i))))
	}
	return b.bytes[i]
}

func jsonInput(name string, args []runtime.Value) (jsonBytes, error) {
	if len(args) != 1 {
		return jsonBytes{}, fmt.Errorf("jsonwire.%s: want 1 argument, got %d", name, len(args))
	}
	switch s := runtime.Unwrap(args[0]).(type) {
	case *runtime.Slice:
		if b, ok := s.Bytes(); ok {
			return jsonBytes{bytes: b, len: len(b)}, nil
		}
		return jsonBytes{elems: s, len: int(s.Len())}, nil
	case *runtime.TypedNil:
		return jsonBytes{}, nil
	}
	return jsonBytes{}, fmt.Errorf("jsonwire.%s: want a []byte, got %T", name, args[0])
}
