package main

import "fmt"

type Inner[T any] struct{}

func (Inner[T]) read() any { return &later }

type Outer struct{ Inner[int] }

var first = f(Outer{})
var later = 1

func f(o Outer) any { return o.read() }

func main() { fmt.Println(first != nil) }
