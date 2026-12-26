package main

import (
	v1 "encoding/json"
	json "encoding/json/v2"
	"errors"
	"fmt"
)

type In struct{ FooBar int }

func syn(e *v1.SyntaxError) string { return fmt.Sprint(e.Offset, " ", e) }

func classify(err error) string {
	switch e := err.(type) {
	case *v1.SyntaxError:
		return "syntax " + syn(e)
	case *v1.UnmarshalTypeError:
		return "type " + e.Field + " " + e.Value + " " + e.Type.String()
	case *v1.InvalidUnmarshalError:
		return "invalid " + fmt.Sprint(e.Type)
	case *v1.MarshalerError:
		return "marshaler " + e.Unwrap().Error()
	case *v1.UnsupportedTypeError:
		return "unsupported " + e.Type.String()
	case nil:
		return "ok"
	}
	return fmt.Sprintf("other %T", err)
}

type Bad struct{}

func (Bad) MarshalJSON() ([]byte, error) { return nil, errors.New("bad") }

func run(d json.Options) {
	var in In
	for _, s := range []string{`{`, `{"FooBar":"x"}`, `{"FooBar":1}`, `[]`} {
		fmt.Println(classify(json.Unmarshal([]byte(s), &in, d)), "|", classify(v1.Unmarshal([]byte(s), &in)))
	}
	fmt.Println(classify(json.Unmarshal([]byte(`1`), nil, d)))
	_, err := json.Marshal(Bad{}, d)
	fmt.Println(classify(err))
	_, err = json.Marshal(func() {}, d)
	fmt.Println(classify(err))
}

// Under the v1 options, v2 reports the error types of encoding/json.
func main() {
	run(v1.DefaultOptionsV1())
	run(v1.ReportErrorsWithLegacySemantics(true))
	_, err := json.Marshal(Bad{}, v1.DefaultOptionsV1())
	if e, ok := errors.AsType[*v1.MarshalerError](fmt.Errorf("w: %w", err)); ok {
		fmt.Println(e, e.Type)
	}
	var list []*v1.MarshalerError
	var me *v1.MarshalerError
	if errors.As(err, &me) {
		list = append(list, me)
	}
	fmt.Println(len(list), list[0].Err)
}
