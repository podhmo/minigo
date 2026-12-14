package main

import "fmt"

type inner struct{ read int }
type outer struct{ inner }

func (outer) read() any { return &later }

var first = f(outer{})
var later = 1

func f(o outer) any { return o.read() }

func main() { fmt.Println(first != nil) }
