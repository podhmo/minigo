// A bufio.Writer or Reader made with nil and given its stream by Reset.
package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
)

func main() {
	w := bufio.NewWriterSize(nil, 16)
	w.Reset(os.Stdout)
	fmt.Fprintln(w, "hi")
	w.Flush()
	w.Reset(nil)
	w = bufio.NewWriter(nil)
	w.Reset(os.Stdout)
	fmt.Fprintln(w, "hi")
	w.Flush()
	var r io.Reader
	b := bufio.NewReader(r)
	b.Reset(strings.NewReader("abc\n"))
	fmt.Println(b.ReadString('\n'))
	b = bufio.NewReaderSize(nil, 16)
	b.Reset(strings.NewReader("abc\n"))
	fmt.Println(b.ReadString('\n'))
}
