package main

import (
	"fmt"
	"math/bits"
)

func main() {
	defer func() { fmt.Println(recover()) }()
	bits.Div64(1, 0, 0)
}
