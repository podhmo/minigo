package main

import "fmt"

type term struct{}

func (term) read() any { return &later }

var first = f(term{})
var later = 1

func f(read term) any { return read.read() }

func main() { fmt.Println(first != nil) }
