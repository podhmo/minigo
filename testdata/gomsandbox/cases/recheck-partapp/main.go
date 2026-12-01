package main

import "fmt"

func add(a, b int) int { return a + b }
func main()            { add1 := func(x int) int { return add(1, x) }; fmt.Println(add1(2), add(2, 3)) }
