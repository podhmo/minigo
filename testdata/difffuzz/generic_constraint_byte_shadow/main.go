package main

import "fmt"

type byte = string
type myRune rune

func id[T byte](x T) T         { return x }
func near[T ~byte](x T) T      { return x }
func r[T ~int32](x T) T        { return x }
func u[T uint8 | ~rune](x T) T { return x }

func main() { fmt.Println(id("a"), near("b"), r(myRune(3)), u(uint8(1)), u('x'), u(myRune(4))) }
