package main

import (
	"fmt"
	"math/bits"
)

const words = 128 / bits.UintSize
const w2 = bits.UintSize / 8

type B struct {
	in  *int
	arr [words]uint
	b2  [w2]int
}

func main() {
	var b B
	fmt.Println(words, len(b.arr), len(b.b2), len([words]int{}), bits.UintSize)
}
