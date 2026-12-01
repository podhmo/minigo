package main

import "fmt"

func maybe(ok bool) *int {
	if !ok {
		return nil
	}
	x := 1
	return &x
}
func main() { var p *int; fmt.Println(p == nil, maybe(false) == nil, maybe(true) == nil) }
