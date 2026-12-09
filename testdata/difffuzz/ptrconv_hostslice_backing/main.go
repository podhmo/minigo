package main

import (
	"bytes"
	"fmt"
)

type P *[]byte

func main() {
	var b bytes.Buffer
	b.WriteString("ab")
	var xs []byte
	var p P = &xs
	*p = b.Bytes()
	xs[0] = 'z'
	fmt.Println(b.String())
}
