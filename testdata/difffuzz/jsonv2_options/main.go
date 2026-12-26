package main

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

type U struct {
	Name string         `json:"name"`
	Age  int            `json:"age"`
	F    float64        `json:"f"`
	Tags []string       `json:"tags"`
	Attr map[string]int `json:"attr"`
	Opt  *int           `json:"opt"`
	Zero int            `json:"zero,omitzero"`
}

type Z struct {
	A int
	B string
	T time.Time
	P *int
}

// msg is err's text. v2 picks "cannot" or "unable to" at random, once per
// process.
func msg(err error) string {
	return strings.ReplaceAll(fmt.Sprint(err), "unable to", "cannot")
}

func show(name string, v any, opts ...json.Options) {
	b, err := json.Marshal(v, opts...)
	fmt.Printf("%s: %s %v\n", name, b, msg(err))
}

func un[T any](name, src string, opts ...json.Options) {
	var v T
	err := json.Unmarshal([]byte(src), &v, opts...)
	fmt.Printf("%s: %+v %v\n", name, v, msg(err))
	var se *json.SemanticError
	if errors.As(err, &se) {
		fmt.Println(" semantic", se.JSONPointer, se.ByteOffset, se.JSONKind, se.GoType, errors.Is(err, json.ErrUnknownName))
	}
	var sy *jsontext.SyntacticError
	if errors.As(err, &sy) {
		fmt.Println(" syntactic", sy.JSONPointer, sy.ByteOffset, errors.Is(err, jsontext.ErrDuplicateName))
	}
}

// The options of encoding/json/v2 and jsontext, on and off.
func main() {
	u := U{Name: "a<b>&\u2028", Age: 3, F: 1.5}
	for _, b := range []bool{true, false} {
		show("nilslice", u, json.FormatNilSliceAsNull(b))
		show("nilmap", u, json.FormatNilMapAsNull(b))
		show("omitzero", Z{}, json.OmitZeroStructFields(b))
		show("strnum", u, json.StringifyNumbers(b))
		show("html", u, jsontext.EscapeForHTML(b))
		show("js", u, jsontext.EscapeForJS(b))
		show("multi", u, jsontext.Multiline(b))
		show("colon", u, jsontext.SpaceAfterColon(b))
		show("comma", u, jsontext.SpaceAfterComma(b))
		show("utf8", "a\xffb", jsontext.AllowInvalidUTF8(b))
		un[U]("case", `{"NAME":"x","age":4}`, json.MatchCaseInsensitiveNames(b))
		un[U]("unknown", `{"name":"x","zz":4}`, json.RejectUnknownMembers(b))
		un[U]("strnum", `{"age":"4","f":"2.5"}`, json.StringifyNumbers(b))
		un[map[string]any]("dup", `{"a":1,"a":2}`, jsontext.AllowDuplicateNames(b))
		un[string]("utf8", "\"a\xffb\"", jsontext.AllowInvalidUTF8(b))
		raw := jsontext.Value(`{"b":1.50, "a":10000000000000000000001, "s":"\u0041\/"}`)
		show("rawfloat", raw, jsontext.CanonicalizeRawFloats(b))
		show("rawint", raw, jsontext.CanonicalizeRawInts(b))
		show("rawstr", raw, jsontext.PreserveRawStrings(b))
		show("reorder", raw, jsontext.ReorderRawObjects(b))
	}
	show("det", map[string]int{"c": 1, "a": 2, "b": 3}, json.Deterministic(true))
	show("det", map[int]bool{10: true, 9: false, -1: true}, json.Deterministic(true))
	show("indent", u, jsontext.WithIndent("  "))
	show("prefix", map[string][]int{"a": {1, 2}}, jsontext.WithIndentPrefix("\t\t"), jsontext.WithIndent("\t"))
	show("join", u, json.JoinOptions(json.FormatNilSliceAsNull(true), json.StringifyNumbers(true)), json.StringifyNumbers(false))
	show("v2", u, json.FormatNilSliceAsNull(true), json.DefaultOptionsV2())

	ms := json.JoinMarshalers(
		json.MarshalFunc(func(t time.Time) ([]byte, error) { return []byte(`"T"`), nil }),
		json.MarshalToFunc(func(e *jsontext.Encoder, s string) error {
			if s == "skip" {
				return errors.ErrUnsupported
			}
			return e.WriteToken(jsontext.String(strings.ToUpper(s)))
		}),
	)
	show("marshalers", []any{"a", "skip", time.Unix(0, 0), 1}, json.WithMarshalers(ms))
	us := json.JoinUnmarshalers(
		json.UnmarshalFunc(func(b []byte, p *int) error { *p = len(b); return nil }),
		json.UnmarshalFromFunc(func(d *jsontext.Decoder, p *string) error {
			t, err := d.ReadToken()
			if err != nil {
				return err
			}
			*p = "<" + t.String() + ">"
			return nil
		}),
	)
	un[U]("unmarshalers", `{"name":"n","age":12345,"tags":["a"]}`, json.WithUnmarshalers(us))

	b, ok := json.GetOption(json.Deterministic(true), json.Deterministic)
	fmt.Println(b, ok)
	b, ok = json.GetOption(json.JoinOptions(json.Deterministic(false)), json.Deterministic)
	fmt.Println(b, ok)
	s, ok := json.GetOption(jsontext.WithIndent("  "), jsontext.WithIndent)
	fmt.Printf("%q %v\n", s, ok)
	s, ok = json.GetOption(json.Deterministic(true), jsontext.WithIndent)
	fmt.Printf("%q %v\n", s, ok)
	m, ok := json.GetOption(json.WithMarshalers(ms), json.WithMarshalers)
	fmt.Println(m == ms, ok)

	var sb strings.Builder
	enc := jsontext.NewEncoder(&sb, jsontext.SpaceAfterColon(true), json.FormatNilSliceAsNull(true))
	fmt.Println(json.MarshalEncode(enc, map[string][]int{"a": nil}))
	fmt.Println(json.MarshalEncode(enc, map[string][]int{"a": nil}, json.FormatNilSliceAsNull(false)))
	fmt.Print(sb.String())
	dec := jsontext.NewDecoder(strings.NewReader(`{"a":1,"a":2} {"NAME":"q"} x`), jsontext.AllowDuplicateNames(true), json.MatchCaseInsensitiveNames(true))
	var mm map[string]int
	fmt.Println(json.UnmarshalDecode(dec, &mm), mm)
	var uu U
	fmt.Println(json.UnmarshalDecode(dec, &uu), uu.Name)
	fmt.Println(json.UnmarshalDecode(dec, &uu))
	fmt.Println(json.UnmarshalRead(io.LimitReader(strings.NewReader(`"1"`), 9), &uu.Age, json.StringifyNumbers(true)), uu.Age)
	v := jsontext.Value(`{"b": 1.0, "a": [ 1 ]}`)
	fmt.Println(v.Format(jsontext.Multiline(true), jsontext.ReorderRawObjects(true)), string(v))
	out, err := jsontext.AppendFormat(nil, `{"b": 1.0}`, jsontext.CanonicalizeRawFloats(true))
	fmt.Println(string(out), err)
	func() {
		defer func() { fmt.Println(recover()) }()
		jsontext.WithIndent("x")
	}()
}
