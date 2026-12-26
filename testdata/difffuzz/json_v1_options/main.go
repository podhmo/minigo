package main

import (
	v1 "encoding/json"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

type Ptr struct{ N int }

func (p *Ptr) MarshalJSON() ([]byte, error) { return []byte(`"ptr"`), nil }

type Bad struct{}

func (Bad) MarshalJSON() ([]byte, error) { return nil, errors.New("bad") }

type BadText struct{}

func (BadText) MarshalText() ([]byte, error) { return nil, errors.New("badtext") }

type Rec struct {
	A int            `json:"a,omitempty"`
	P *int           `json:"p,omitempty"`
	S string         `json:"s,string"`
	B [3]byte        `json:"b"`
	M map[string]int `json:"m"`
	L []int          `json:"l"`
	D time.Duration  `json:"d"`
}
type In struct {
	FooBar int
	Arr    [2]int
	T      []int
	Dur    time.Duration
	When   time.Time
	Raw    []byte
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

// Every option encoding/json exports, passed to encoding/json/v2.
func main() {
	d := v1.DefaultOptionsV1()
	show("default", Rec{S: "x<y"}, d)
	show("dur", time.Second, v1.FormatDurationAsNano(true))
	show("dur off", time.Second, d, v1.FormatDurationAsNano(false), v1.ReportErrorsWithLegacySemantics(false))
	show("bytearr", [3]byte{1, 2, 3}, v1.FormatByteArrayAsArray(true))
	type E struct {
		A bool `json:",omitempty"`
		B int  `json:",omitempty"`
	}
	show("omitempty", E{})
	show("omitempty", E{}, v1.OmitEmptyWithLegacySemantics(true))
	type S struct {
		A string `json:",string"`
	}
	show("string", S{"q"}, v1.StringifyWithLegacySemantics(true))
	show("call", []any{Ptr{1}, &Ptr{1}}, v1.CallMethodsWithLegacySemantics(true))
	show("call", map[string]Ptr{"a": {1}}, v1.CallMethodsWithLegacySemantics(true))
	type NB []byte
	type X byte
	show("bytes", []X{1, 2}, v1.FormatBytesWithLegacySemantics(true))
	show("bytes", []X{1, 2})
	show("overrides", map[string][]int{"a": nil}, d, json.DefaultOptionsV2())
	show("join", map[string][]int{"b": nil, "a": nil}, json.JoinOptions(d, jsontext.WithIndent(" ")))

	v, ok := json.GetOption(d, v1.FormatDurationAsNano)
	fmt.Println(v, ok)
	v, ok = json.GetOption(json.DefaultOptionsV2(), v1.FormatDurationAsNano)
	fmt.Println(v, ok)
	v, ok = json.GetOption(v1.MergeWithLegacySemantics(true), v1.FormatDurationAsNano)
	fmt.Println(v, ok)

	un := func(name, src string, opts ...json.Options) {
		in := In{T: []int{1, 2, 3}}
		err := json.Unmarshal([]byte(src), &in, opts...)
		fmt.Printf("%s: %+v %v\n", name, in, msg(err))
	}
	un("arr", `{"Arr":[1]}`, v1.UnmarshalArrayFromAnyLength(true))
	un("arr", `{"Arr":[1,2,3]}`, v1.UnmarshalArrayFromAnyLength(true))
	un("arr", `{"Arr":[1,2,3]}`)
	un("case", `{"foo_bar":1}`, json.MatchCaseInsensitiveNames(true))
	un("case", `{"foo_bar":1}`, json.MatchCaseInsensitiveNames(true), v1.MatchCaseSensitiveDelimiter(true))
	un("case", `{"foobar":1}`, d)
	un("merge", `{"T":null,"FooBar":null}`, v1.MergeWithLegacySemantics(true))
	un("time", `{"When":"2020-01-02T3:04:05Z"}`, v1.ParseTimeWithLooseRFC3339(true))
	un("time", `{"When":"2020-01-02T3:04:05Z"}`)
	un("raw", "{\"Raw\":\"AQ\\r\\nI=\"}", v1.ParseBytesWithLooseRFC4648(true))
	un("raw", "{\"Raw\":\"AQ\\r\\nI=\"}")

	fmt.Println("-- errors")
	_, err := json.Marshal(Bad{}, d)
	fmt.Printf("%T %v\n", err, err)
	var me *v1.MarshalerError
	fmt.Println(errors.As(err, &me))
	if me != nil {
		fmt.Println(me.Type, me.Err)
	}
	_, err = json.Marshal(BadText{}, d)
	fmt.Printf("%T %v\n", err, err)
	_, err = json.Marshal(make(chan int), d)
	fmt.Printf("%T %v\n", err, err)
	var ute *v1.UnsupportedTypeError
	fmt.Println(errors.As(err, &ute))
	_, err = json.Marshal(math.NaN(), d)
	fmt.Printf("%T %v\n", err, err)
	var uve *v1.UnsupportedValueError
	fmt.Println(errors.As(err, &uve))
	var in In
	err = json.Unmarshal([]byte(`{"FooBar":"x"}`), &in, d)
	fmt.Printf("%T %v\n", err, err)
	var te *v1.UnmarshalTypeError
	if errors.As(err, &te) {
		fmt.Println(te.Value, te.Type, te.Offset, te.Struct, te.Field)
	}
	_, isT := err.(*v1.UnmarshalTypeError)
	fmt.Println(isT)
	err = json.Unmarshal([]byte(`{"FooBar":1`), &in, d)
	fmt.Printf("%T %v\n", err, err)
	var se *v1.SyntaxError
	if errors.As(err, &se) {
		fmt.Println(se.Offset)
	}
	err = json.Unmarshal([]byte(`{}`), in, d)
	fmt.Printf("%T %v\n", err, err)
	var ie *v1.InvalidUnmarshalError
	fmt.Println(errors.As(err, &ie))
	err = json.Unmarshal([]byte(`{"zz":1}`), &in, d, json.RejectUnknownMembers(true))
	fmt.Printf("%T %v\n", err, err)
	var sb strings.Builder
	fmt.Println(json.MarshalWrite(&sb, map[string]any{"b": 1, "a": "<"}, d), sb.String())
}
