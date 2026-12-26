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
	for len(b) > n && (b[n] == ' ' || b[n] == '\t' || b[n] == '\r' || b[n] == '\n') {
		n++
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
	if len(b) == 0 || b[0] != '"' {
		return int64(0), nil
	}
	for i, c := range b[1:] {
		switch {
		case c == '"':
			return int64(i + 2), nil
		case c < ' ' || c >= utf8.RuneSelf || c == '\\' || c == '<' || c == '>' || c == '&':
			return int64(0), nil
		}
	}
	return int64(0), nil
}

func jsonInput(name string, args []runtime.Value) ([]byte, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("jsonwire.%s: want 1 argument, got %d", name, len(args))
	}
	switch s := runtime.Unwrap(args[0]).(type) {
	case *runtime.Slice:
		if b, ok := s.Bytes(); ok {
			return b, nil
		}
		b := make([]byte, s.Len())
		for i := range b {
			b[i] = byte(wordOf(s.Elem(int64(i))))
		}
		return b, nil
	case *runtime.TypedNil:
		return nil, nil
	}
	return nil, fmt.Errorf("jsonwire.%s: want a []byte, got %T", name, args[0])
}
