package main

import (
	"encoding/json"
	"fmt"
	"os"
)

func null() any { return nil }

// json.Marshal takes the nil literal, a nil interface and a typed nil.
func main() {
	p := func(b []byte, err error) { fmt.Println(string(b), err) }
	p(json.Marshal(nil))
	p(json.MarshalIndent(nil, "", " "))
	var x any
	p(json.Marshal(x))
	p(json.Marshal(null()))
	p(json.Marshal([]any{nil}))
	fmt.Println(json.NewEncoder(os.Stdout).Encode(nil))
	var e error
	p(json.Marshal(e))
	var m map[string]int
	p(json.Marshal(m))
}
