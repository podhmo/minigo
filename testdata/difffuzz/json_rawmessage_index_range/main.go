package main

import (
	"encoding/json"
	"fmt"
)

type Envelope struct {
	Payload json.RawMessage
}

func try(name string, f func()) {
	defer func() { fmt.Println(name, recover()) }()
	f()
}

func main() {
	// a declared RawMessage indexes, slices and ranges as a []byte
	var raw json.RawMessage
	fmt.Println(raw == nil, raw != nil, nil == raw, raw[:] == nil, len(raw[0:0]))
	for range raw {
		fmt.Println("unreachable")
	}
	try("read", func() { fmt.Println(raw[0]) })
	try("write", func() { raw[0] = 1 })
	try("slice", func() { fmt.Println(raw[:1]) })
	fmt.Println(string(raw)+"|", []byte(raw) == nil)

	fmt.Println(json.Unmarshal([]byte(`"banana"`), &raw))
	fmt.Println(raw == nil, raw != nil, raw[1], raw[len(raw)-1] == '"')
	fmt.Println(string(raw[1:3]), string(raw[:2]), string(raw[6:]), string(raw[:]), cap(raw[1:2:3]))
	for i, c := range raw {
		fmt.Print(i, ":", string(rune(c)), " ")
	}
	fmt.Println()
	try("read", func() { fmt.Println(raw[99]) })
	try("slice", func() { fmt.Println(raw[3:99]) })

	// element writes reach every alias of the backing
	alias, sub, p := raw, raw[1:3], &raw
	raw[1] = 'c'
	raw[2]++
	raw[3] += 2
	fmt.Println(string(raw), string(alias), string(sub))
	sub[0] = 'Z'
	(*p)[4] = 'Q'
	e := &raw[5]
	*e = 'W'
	raw[0], raw[7] = '<', '>'
	fmt.Println(string(raw), string((*p)[1:3]), *p == nil)
	clear(raw)
	fmt.Println([]byte(raw))
	raw = nil
	fmt.Println(raw == nil, *p == nil, len(raw))

	// a struct field, a map element and a slice element read the same way
	var env Envelope
	fmt.Println(env.Payload == nil)
	fmt.Println(json.Unmarshal([]byte(`{"Payload":[1,2]}`), &env))
	env.Payload[1] = '7'
	fmt.Println(env.Payload[0] == '[', string(env.Payload[1:]), env.Payload == nil)
	m := map[string]json.RawMessage{"a": env.Payload}
	l := []json.RawMessage{env.Payload, nil}
	m["a"][3] = '8'
	fmt.Println(m["b"] == nil, string(m["a"][1:4]), l[1] == nil, string(l[0]))

	// a zero one still encodes as null
	var zero Envelope
	b, err := json.Marshal(zero)
	fmt.Println(string(b), err)
	b, err = zero.Payload.MarshalJSON()
	fmt.Println(string(b), err)
}
