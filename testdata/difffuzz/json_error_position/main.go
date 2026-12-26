// Struct members are written into the enclosing document: errors below
// them report their position in it, and encoder options reach them.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
)

type Bad map[bool]int

type Inner struct {
	Pad string
	M   Bad `json:"m/~é"`
}

type Outer struct {
	N     int `json:",string"`
	Inner Inner
	List  []Inner
	Any   any
}

type Text struct{ s string }

func (t Text) MarshalText() ([]byte, error) {
	if t.s == "" {
		return nil, errors.New("empty text")
	}
	return []byte(t.s), nil
}

type Raw struct{ s string }

func (r Raw) MarshalJSON() ([]byte, error) { return []byte(r.s), nil }

type Tail struct {
	A int
	V any
}

func show(v any) {
	b, err := json.Marshal(v)
	fmt.Println(string(b), err)
}

func main() {
	bad := Bad{true: 1}
	show(bad)
	show(struct{ A Bad }{bad})
	show(Outer{Inner: Inner{M: bad}})
	show(Outer{Inner: Inner{Pad: "é<\xff"}, List: []Inner{{}, {M: bad}}})
	show(Outer{Any: map[string]any{"x": []any{1, Tail{V: bad}}}})
	show(map[string]any{"k": Tail{1, bad}})
	show([]*Tail{nil, {2, bad}})
	show([2]Tail{{1, 2}, {3, map[struct{ X int }]int{{1}: 1}}})

	show(Tail{1, func() {}})
	show(Tail{1, Tail{2, make(chan int)}})
	show(Tail{1, []float64{1, math.NaN()}})
	show(Tail{1, json.Number("1x")})
	show(Tail{1, Raw{"{"}})
	show(Tail{1, Raw{"[1, 2] "}})
	show(Tail{1, Raw{`{"a":1,"a":"<\ud800>"}`}})
	show(Tail{1, Text{}})
	show(Tail{1, Text{"<a>"}})
	show(Tail{1, map[Text]int{{"b"}: 1, {"a"}: 2}})
	show(Tail{1, "<\xff&\u2028>"})
	show(Tail{1, []Tail{}})
	show(Tail{1, []Tail(nil)})

	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	fmt.Println(enc.Encode(Tail{1, []any{"<&>", Tail{2, Text{"<b>"}}, Raw{`"<c>"`}}}))
	enc.SetIndent(">", "  ")
	fmt.Println(enc.Encode(Tail{1, map[string]any{"<": Tail{2, []int{}}, "e": struct{}{}}}))
	fmt.Println(enc.Encode(Tail{1, bad}))

	b, err := json.MarshalIndent(Outer{List: []Inner{{}}}, "", " ")
	fmt.Println(string(b), err)

	var deep any = 1
	for range 200 {
		deep = Tail{V: deep}
	}
	b, err = json.Marshal(deep)
	fmt.Println(len(b), strings.Count(string(b), "{"), err)
}
