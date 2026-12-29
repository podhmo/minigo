package main

import "fmt"

type AnyInt[X any] int

func (AnyInt[X]) M() string { return "M" }

type U = AnyInt[string]

func main() { x := U(0); fmt.Println(x.M(), U.M(x)) }
