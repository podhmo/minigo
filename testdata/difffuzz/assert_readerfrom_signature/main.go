// An assertion to io.ReaderFrom compares the signature of the method.
package main

import (
	"fmt"
	"io"
	"net"
)

type A struct{}

func (A) ReadFrom(p []byte) (int, net.Addr, error) { panic("no") }

type B struct{}

func (B) ReadFrom(r io.Reader) (int64, error) { panic("no") }
func main() {
	var a, b any = A{}, B{}
	_, x := a.(io.ReaderFrom)
	_, y := b.(io.ReaderFrom)
	fmt.Println(x, y)
	z := io.ReaderFrom(B{})
	fmt.Println(z)
}
