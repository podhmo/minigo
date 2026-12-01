package main

import (
	"encoding/json"
	"fmt"
)

type Alias = json.RawMessage
type Defined json.RawMessage
type Custom json.RawMessage

func (c *Custom) UnmarshalJSON(data []byte) error {
	*c = Custom(`"custom"`)
	return nil
}

func main() {
	var ma map[string]Alias
	err := json.Unmarshal([]byte(`{"a":{"x":1}}`), &ma)
	fmt.Println("alias-map:", err == nil, len(ma["a"]), string(ma["a"]))

	var inner map[string]int
	err = json.Unmarshal(ma["a"], &inner)
	fmt.Println("alias-nested:", err == nil, inner["x"])

	var dn Defined
	err = json.Unmarshal([]byte(`{"x":1}`), &dn)
	fmt.Println("defined-object:", err)

	err = json.Unmarshal([]byte(`"aGk="`), &dn)
	fmt.Println("defined-string:", err == nil, string(dn), len(dn))

	var cu Custom
	err = json.Unmarshal([]byte(`{"x":1}`), &cu)
	fmt.Println("custom-method:", err == nil, string(cu), len(cu))
}
