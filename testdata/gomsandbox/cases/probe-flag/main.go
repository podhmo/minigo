package main

import (
	"flag"
	"fmt"
)

func main() {
	name := flag.String("name", "go", "name")
	n := flag.Int("n", 1, "count")
	flag.Parse()
	for i := 0; i < *n; i++ {
		fmt.Println(*name)
	}
}
