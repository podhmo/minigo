package main

import (
	"encoding/json"
	"fmt"
	"slices"
)

type Envelope struct {
	Payload json.RawMessage
}

func has(r json.RawMessage, c byte) bool { return slices.Contains(r, c) }

func main() {
	// a declared RawMessage is a []byte to the slices functions
	var raw json.RawMessage
	fmt.Println(slices.Contains(raw, 'a'), slices.Index(raw, 'a'))
	fmt.Println(json.Unmarshal([]byte(`"banana"`), &raw))
	fmt.Println(slices.Contains(raw, 'a'), slices.Contains(raw, 'z'))
	fmt.Println(slices.Index(raw, 'n'), slices.Index(raw, 'z'))
	c := byte('b')
	fmt.Println(slices.Contains(raw, c), has(raw, 'b'), has(raw, 'q'))
	fmt.Println(slices.ContainsFunc(raw, func(b byte) bool { return b == 'n' }))
	fmt.Println(slices.IndexFunc(raw, func(b byte) bool { return b == 'n' }))
	fmt.Println(slices.Equal(raw, json.RawMessage(`"banana"`)), slices.Equal(raw, json.RawMessage(`"x"`)))
	fmt.Println(slices.Compare(raw, json.RawMessage(`"bz"`)))
	fmt.Println(slices.Max(raw), slices.Min(raw), slices.IsSorted(raw))

	// a struct field, a pointer and a copy read the same way
	var e Envelope
	fmt.Println(json.Unmarshal([]byte(`{"Payload":[1,2]}`), &e))
	fmt.Println(slices.Contains(e.Payload, ','), slices.Contains(e.Payload, 'x'))
	p := &raw
	fmt.Println(slices.Contains(*p, 'a'))
	cp := raw
	fmt.Println(slices.Index(cp, 'a'))

	// Clone detaches from the source
	cl := slices.Clone(raw)
	fmt.Println(string(cl))
	slices.Sort(cl)
	fmt.Println(string(cl), string(raw), slices.IsSorted(cl))

	// in-place functions reach the declared variable
	slices.Reverse(raw)
	fmt.Println(string(raw))
	slices.Sort(raw)
	fmt.Println(string(raw))
	i, ok := slices.BinarySearch(raw, 'b')
	fmt.Println(i, ok)
	fmt.Println(string(slices.Compact(slices.Clone(raw))))
	fmt.Println(string(slices.Insert(raw, 1, '!')), string(slices.Concat(raw, raw)))

	// it still decodes and encodes afterwards
	fmt.Println(json.Unmarshal([]byte(`[3]`), &raw), string(raw), slices.Contains(raw, '3'))
	out, err := json.Marshal(raw)
	fmt.Println(string(out), err)
}
