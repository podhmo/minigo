package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"syscall"
)

func conn(w io.Writer) (syscall.RawConn, bool) {
	f, ok := w.(syscall.Conn)
	if !ok {
		return nil, false
	}
	c, err := f.SyscallConn()
	if err != nil {
		return nil, false
	}
	return c, true
}

func main() {
	c, ok := conn(&bytes.Buffer{})
	fmt.Println(c == nil, ok)
	c, ok = conn(os.Stdin)
	fmt.Println(c == nil, ok)
	n := -1
	err := c.Control(func(fd uintptr) { n = int(fd) })
	fmt.Println(n >= 0, err)
}
