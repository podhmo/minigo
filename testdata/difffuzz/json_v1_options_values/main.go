package main

import (
	v1 "encoding/json"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"fmt"
	"strings"
)

func legacy(on bool) []v1.Options {
	var opts []v1.Options
	if on {
		opts = append(opts, v1.DefaultOptionsV1())
	}
	return opts
}

func with(o v1.Options) json.Options { return o }

type config struct {
	opts v1.Options
	each []json.Options
}

// The options of encoding/json are ordinary values of the Options type it
// shares with encoding/json/v2 and jsontext.
func main() {
	r := v1.RawMessage(`{"x": [1, 2]}`)
	for _, on := range []bool{false, true} {
		b, err := json.Marshal(map[string]any{"r": r, "s": []int(nil)}, append(legacy(on), json.Deterministic(true))...)
		fmt.Println(string(b), err)
		var got struct{ R v1.RawMessage }
		err = json.Unmarshal([]byte(`{"R":{"k":[1]}}`), &got, legacy(on)...)
		fmt.Println(string(got.R), err)
	}
	var o v1.Options = v1.FormatDurationAsNano(true)
	var o2 json.Options = o
	var o3 jsontext.Options = o2
	fmt.Println(o3 != nil, with(v1.DefaultOptionsV1()) == v1.DefaultOptionsV1())

	f := v1.OmitEmptyWithLegacySemantics
	b, err := json.Marshal(struct {
		A int `json:",omitempty"`
	}{}, f(true))
	fmt.Println(string(b), err)
	fs := map[string]func(bool) v1.Options{"dur": v1.FormatDurationAsNano, "case": v1.MatchCaseSensitiveDelimiter}
	fmt.Println(len(fs), fs["dur"](true) == v1.FormatDurationAsNano(true))

	c := config{opts: v1.DefaultOptionsV1(), each: []json.Options{jsontext.WithIndent(" ")}}
	c.each = append(c.each, c.opts)
	b, err = json.Marshal(map[string][]int{"b": nil, "a": {1}}, c.each...)
	fmt.Println(string(b), err)

	var sb strings.Builder
	enc := jsontext.NewEncoder(&sb, v1.DefaultOptionsV1())
	fmt.Println(json.MarshalEncode(enc, "<"), json.MarshalEncode(enc, []int(nil)))
	fmt.Print(sb.String())

	// the host-bound side of encoding/json keeps working next to them.
	b, err = v1.Marshal(map[string][]int{"a": nil})
	fmt.Println(string(b), err)
}
