package main

import (
	"encoding/json"
	"fmt"
)

type payload struct {
	EmptyPtr    *string `json:"emptyPtr,omitempty"`
	NilPtr      *string `json:"nilPtr,omitempty"`
	Iface       any     `json:"iface,omitempty"`
	NilIface    any     `json:"nilIface,omitempty"`
	EmptyString string  `json:"emptyString,omitempty"`
	EmptySlice  []int   `json:"emptySlice,omitempty"`
}

func main() {
	empty := ""
	b, err := json.Marshal(payload{EmptyPtr: &empty, Iface: empty})
	if err != nil {
		panic(err)
	}
	fmt.Println(string(b))
}
