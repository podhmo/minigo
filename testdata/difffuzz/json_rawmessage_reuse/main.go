package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
)

type Envelope struct {
	Kind    string
	Payload json.RawMessage
}

func main() {
	// a declared RawMessage reads as the []byte source of later calls
	var raw json.RawMessage
	fmt.Println(json.Unmarshal([]byte(`{"a": [1, 2], "b": "x"}`), &raw))

	var v any
	fmt.Println(json.Unmarshal(raw, &v), v)
	var m map[string]json.RawMessage
	fmt.Println(json.Unmarshal(raw, &m), string(m["a"]))
	var s struct {
		A []int
		B string
	}
	fmt.Println(json.Unmarshal(raw, &s), s)

	fmt.Println(json.Valid(raw))
	var buf bytes.Buffer
	fmt.Println(json.Compact(&buf, raw), buf.String())
	buf.Reset()
	fmt.Println(json.Indent(&buf, raw, "", "  "), buf.String())
	ok, err := regexp.Match(`"b"`, raw)
	fmt.Println(ok, err)

	// reading it as a source leaves it intact, and it decodes again
	fmt.Println(string(raw))
	fmt.Println(json.Unmarshal([]byte(`[3]`), &raw), string(raw))
	var xs []int
	fmt.Println(json.Unmarshal(raw, &xs), xs)

	// struct field, assigned copy and function parameter
	var e Envelope
	fmt.Println(json.Unmarshal([]byte(`{"Kind":"k","Payload":{"n":1}}`), &e))
	var n map[string]int
	fmt.Println(json.Unmarshal(e.Payload, &n), n)
	cp := raw
	decode := func(r json.RawMessage) (out []int, err error) {
		err = json.Unmarshal(r, &out)
		return
	}
	fmt.Println(decode(cp))

	// a zero RawMessage is empty input
	var zero json.RawMessage
	fmt.Println(json.Unmarshal(zero, &v))
	fmt.Println(json.Valid(zero))
}
