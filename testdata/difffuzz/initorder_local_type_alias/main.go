package main

import "fmt"

type holder struct{ read int }
type other struct{}

func (other) read() any { return &later }

var first = f()
var later = 1

func f() any {
	type holder = other
	var h holder
	return h.read()
}

func main() { fmt.Println(first != nil) }
