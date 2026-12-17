package main

import (
	"fmt"

	"example.com/app/lib"
)

// helper is exported in package main, which nothing can import.
func helper() int { return 1 }

func main() {
	fmt.Println(lib.Used(), lib.Load(), lib.Leveled(), helper(), aliased())
	lib := struct{ Shadowed int }{}
	_ = lib.Shadowed
}
