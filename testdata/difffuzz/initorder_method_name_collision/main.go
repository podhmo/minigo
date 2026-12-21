package main

import "fmt"

var seq int

func next() int { seq++; return seq }

type B struct{}

func (B) read() int { return later }

type A struct{}

func (A) read() int { return 0 }

var first = f(A{})
var later = next()

func f(a A) int { return a.read() + next() }
func main()     { fmt.Println(first, later) }
