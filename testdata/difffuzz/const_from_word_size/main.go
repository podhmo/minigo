package main

import (
	"fmt"
	"math/bits"
	"reflect"
	"strings"
)

const words = 128 / bits.UintSize
const bytes = bits.UintSize / 8
const odd = bits.UintSize/7 - 1

type block struct {
	n    int
	w    [words]uint
	b    [bytes]byte
	part [odd * 2]int8
}

func sig(a [words]uint) [bytes]int { return [bytes]int{words: 1, bytes - 1: 2} }

func main() {
	var b block
	fmt.Println(len(b.w), len(b.b), len(b.part), len([words]int{}), len(sig(b.w)), sig(b.w))
	fmt.Println(reflect.TypeOf(b.w), reflect.TypeOf(b), reflect.TypeOf(sig))
	fmt.Println(len(make([]int, words, bytes)), strings.Repeat("x", bytes), b.w == [2]uint{})
	s := []int{0, 1, 2, 3, 4, 5, 6, 7, 8}
	fmt.Println(s[words], s[words:bytes], s[:words:bytes], [...]int{words: 3, 4, bytes: 5})
	fmt.Println(min(words, 5), max(words, 1), 1<<words, uint8(255)>>words, 100/words, 3 == words+1)
	for i := range words {
		fmt.Print(i, " ")
	}
	switch len(s) - 7 {
	case words:
		fmt.Println("words")
	}
	var f float64 = words / 4.0
	const c = words * 1.5
	fmt.Println(f, c, words/4, float32(bytes)/3)
	m := map[int]string{words: "w", bytes: "b"}
	fmt.Println(m[2], m[8], string(rune(words+'a')))
}

const (
	top    = 1 << (^uint(0) >> 58)
	all    = 1<<bits.UintSize - 1
	lowest = -1 << (bits.UintSize - 1)
	half   = all / 2
)

func init() {
	fmt.Println(uint64(top), uint64(all), int64(lowest), half, float64(all))
	const local = words * 0.5
	const w8 = uint8(1) << (words + 1)
	fmt.Println(local, w8, -words, ^words, words == 2.0)
}
