package main

import (
	"embed"
	"fmt"
)

//go:embed hello.txt
var assets embed.FS

func main() { b, e := assets.ReadFile("hello.txt"); fmt.Printf("%s %v\n", b, e) }
