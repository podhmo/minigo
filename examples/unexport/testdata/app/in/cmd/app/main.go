package main

import (
	"fmt"

	"example.com/app/lib"
)

// Helper is exported in package main, which nothing can import.
func Helper() int { return 1 }

func main() {
	fmt.Println(lib.Used(), lib.Load(), lib.Leveled(), Helper(), aliased())
	lib := struct{ Shadowed int }{}
	_ = lib.Shadowed
}
