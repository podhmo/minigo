package main

import "fmt"

func inc(p *int) { *p++ }
func main()      { x := 1; p := &x; inc(p); fmt.Println(x, *p) }
