// A deferred closure sees the nil assigned to a variable of interface type.
package main

import (
	"fmt"
	"net"
)

type rc struct {
	c net.Conn
	n int
}

func (r *rc) Close() error { fmt.Println("close", r.c == nil); return nil }

type closer interface{ Close() error }

func dial(f func() (closer, error)) (closer, error) {
	conn, err := f()
	if err != nil {
		return nil, err
	}
	defer func() {
		if conn != nil {
			conn.Close()
		}
	}()
	c2 := conn
	conn = nil
	return c2, nil
}

func main() {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	c, err := dial(func() (closer, error) {
		c, err := net.Dial("tcp", l.Addr().String())
		return &rc{c: c, n: 1}, err
	})
	fmt.Println(c != nil, err)
	c.Close()
}
