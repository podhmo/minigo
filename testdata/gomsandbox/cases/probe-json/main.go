package main

import (
	"encoding/json"
	"fmt"
)

type item struct {
	Name   string `json:"name"`
	N      int    `json:"n"`
	hidden string
}

func main() {
	b, err := json.Marshal(item{Name: "x", N: 2, hidden: "no"})
	fmt.Printf("%s %v\n", b, err)
	var x item
	err = json.Unmarshal(b, &x)
	fmt.Printf("%s %d %v\n", x.Name, x.N, err)
}
