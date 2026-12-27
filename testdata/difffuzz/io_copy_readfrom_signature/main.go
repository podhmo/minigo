// A ReadFrom of another signature, as net.PacketConn has, is not the one
// io.Copy looks for.
package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
)

type rd struct{ io.Reader }

type pc struct{}

func (pc) Write(p []byte) (int, error)              { fmt.Println("write", string(p)); return len(p), nil }
func (pc) ReadFrom(p []byte) (int, net.Addr, error) { panic("no") }

type rf struct{ io.Writer }

func (r *rf) WriteString(s string) (int, error) { fmt.Println("ws", s); return len(s), nil }
func (r *rf) ReadFrom(x io.Reader) (int64, error) {
	_, ok := x.(rd)
	fmt.Println("rf", ok)
	return io.Copy(r.Writer, x)
}

func main() {
	fmt.Println(io.Copy(pc{}, rd{strings.NewReader("abc")}))
	w := &rf{os.Stdout}
	fmt.Println(io.Copy(w, rd{strings.NewReader("abc\n")}))
	fmt.Println(io.WriteString(w, "q"))
	b := bufio.NewWriter(w)
	fmt.Println(b.ReadFrom(rd{strings.NewReader("def\n")}))
	b.Flush()
	var e *os.File
	p := &os.Stderr
	q := &os.Stderr
	*p = e
	fmt.Println(os.Stderr == nil, p == q)
	os.Stderr = os.Stdout
	fmt.Println(*p == os.Stdout)
}
