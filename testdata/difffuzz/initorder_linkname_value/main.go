package main

import (
	"fmt"
	_ "unsafe"
)

var x = f

//go:linkname f runtime.nanotime
func f() int64

func main() { fmt.Println(x != nil) }
