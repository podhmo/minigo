package main

import (
	"encoding/json"
	"fmt"
)

type P struct{ A int }

func (p P) MarshalJSON() ([]byte, error) { panic("boom") }

type Q struct{ A int }

func (p Q) MarshalText() ([]byte, error) { var m map[string]int; m["a"] = 1; return nil, nil }

type U struct{ A int }

func (p *U) UnmarshalJSON(b []byte) error { panic("ub") }

type K struct{ A int }

func (p K) MarshalText() ([]byte, error) { panic("key") }

func try(n string, f func() any) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println(n, "panic", r)
		}
	}()
	fmt.Println(n, f())
}

func main() {
	for i, v := range []any{P{}, &P{}, []P{{}}, map[string]any{"a": P{}}, Q{}, struct{ X Q }{}, map[K]int{{}: 1}} {
		try(fmt.Sprint(i), func() any { b, err := json.Marshal(v); return fmt.Sprint(string(b), err) })
	}
	try("un", func() any { var u U; return json.Unmarshal([]byte("1"), &u) })
	try("un2", func() any { var u []U; return json.Unmarshal([]byte("[1]"), &u) })
	try("indent", func() any { _, err := json.MarshalIndent(P{}, "", " "); return err })
}
