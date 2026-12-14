package main

import "fmt"

var seq int

func next() int { seq++; return seq }

type holder struct{ read int }
type other struct{}

func (other) read() int { return later }

var first = f(holder{read: next()})
var later = next()

func f(read holder) int { return read.read }

func main() { fmt.Println(first, later) }
