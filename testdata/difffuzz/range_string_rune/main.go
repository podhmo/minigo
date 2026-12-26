package main

import (
	"fmt"
	"unicode"
)

type text string

func next(r rune) rune { return r + 1 }

// The value variable of a range over a string is a rune, not an int.
func main() {
	for i, r := range "aé世\xff" {
		fmt.Printf("%T %T %v\n", i, r, r)
	}
	for _, r := range text("a") {
		var v any = r
		_, isRune := v.(rune)
		_, isInt := v.(int)
		fmt.Println(isRune, isInt)
	}
	for _, r := range "aZ世" {
		r = next(r)
		r = unicode.ToUpper(r)
		r0 := r
		r = unicode.SimpleFold(r0)
		r += 'a' - 'A'
		fmt.Printf("%c %T\n", r, r)
	}
	var r rune
	for _, r = range "xy" {
	}
	fmt.Printf("%c %T\n", r, r)
	counts := map[any]int{}
	for _, r := range "aab" {
		counts[r]++
	}
	fmt.Println(counts['a'], counts[int('a')])
	var rs []any
	for _, r := range "hi" {
		rs = append(rs, r, string(r))
	}
	fmt.Printf("%v %q\n", rs, rs)
}
