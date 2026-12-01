package main

import (
	"encoding/json"
	"fmt"
)

type row struct {
	LongName string `json:"long_name"`
	Count    int    `json:"count,omitempty"`
}

func main() { b, e := json.Marshal(row{LongName: "x"}); fmt.Printf("%s %v\n", b, e) }
