package main

import (
	"encoding/json"
	"fmt"
)

func main() {
	var m map[string]json.RawMessage
	err := json.Unmarshal([]byte(`{"a":{"x":1},"b":[2]}`), &m)
	fmt.Println(err == nil, len(m["a"]), string(m["a"]))

	var inner map[string]int
	err = json.Unmarshal(m["a"], &inner)
	fmt.Println(err == nil, inner["x"])

	var xs []json.RawMessage
	err = json.Unmarshal(m["b"], &xs)
	fmt.Println(err == nil, len(xs), len(xs[0]), string(xs[0]))

	var n int
	err = json.Unmarshal(xs[0], &n)
	fmt.Println(err == nil, n)
}
