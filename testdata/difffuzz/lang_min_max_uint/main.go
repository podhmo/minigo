package main

import "fmt"

func main() {
	a, b := uint(1<<63), uint(3)
	fmt.Println(min(a, b), max(a, b), min(uint64(a), 3))
	x := -1
	fmt.Println(min(uint(x), b), max(uint(x), b), min(uint32(x), 3), min(uintptr(x), 3))
}
