package main

import (
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	dir, e := os.MkdirTemp("", "bitops")
	if e != nil {
		panic(e)
	}
	defer os.RemoveAll(dir)
	p := filepath.Join(dir, "x")
	f, e := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if e != nil {
		panic(e)
	}
	fmt.Fprint(f, "x")
	f.Close()
	b, e := os.ReadFile(p)
	fmt.Printf("%s %v %d %d\n", b, e, os.O_APPEND|os.O_CREATE, 1<<3|2)
}
