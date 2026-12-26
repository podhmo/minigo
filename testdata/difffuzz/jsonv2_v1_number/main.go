package main

import (
	v1 "encoding/json"
	json "encoding/json/v2"
	"fmt"
	"strings"
)

// msg is err's text. v2 picks "cannot" or "unable to" at random, once per
// process.
func msg(err error) string {
	return strings.ReplaceAll(fmt.Sprint(err), "unable to", "cannot")
}

// json.Number is a JSON number under encoding/json/v2 too.
func main() {
	b, err := json.Marshal(map[string]any{"n": v1.Number("12.50")})
	fmt.Println(string(b), err)
	var n v1.Number
	fmt.Println(msg(json.Unmarshal([]byte(`3.10`), &n)), n)
}
