package main

import (
	"encoding/json"
	"fmt"
)

func main() {
	var raw json.RawMessage
	if err := json.Unmarshal([]byte(`{"a":1}`), &raw); err != nil {
		panic(err)
	}
	fmt.Println(len(raw))
	fmt.Println(string(raw))
}
