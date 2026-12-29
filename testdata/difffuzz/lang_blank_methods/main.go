package main

import "fmt"

type T struct{}

func (T) _() {}
func (T) _() {}
func main()  { fmt.Println("ok") }
