package main

import (
	"fmt"
	"unicode/utf8"
)

var seq int

func next() int { seq++; return seq }

var first = [utf8.UTFMax]int{next()}
var UTFMax = next()

func main() { fmt.Println(first[0], UTFMax) }
