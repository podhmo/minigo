// base64, hex and csv accept readers and writers that a script defines.
package main

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

type lb struct {
	line [4]byte
	used int
	out  io.Writer
}

func (l *lb) Write(b []byte) (int, error) { l.used += len(b); return l.out.Write(b) }

type rd struct {
	r io.Reader
	n int
}

func (r *rd) Read(b []byte) (int, error) { n, err := r.r.Read(b); r.n += n; return n, err }
func main() {
	var buf bytes.Buffer
	var l lb
	l.out = &buf
	w := base64.NewEncoder(base64.StdEncoding, &l)
	w.Write([]byte("hello"))
	w.Close()
	fmt.Println(buf.String(), l.used)
	h := hex.NewEncoder(&l)
	h.Write([]byte("hi"))
	fmt.Println(buf.String(), l.used)
	d := hex.Dumper(&l)
	d.Write([]byte("hi"))
	d.Close()
	fmt.Println(buf.String(), l.used)
	c := csv.NewWriter(&l)
	c.Write([]string{"a", "b"})
	c.Flush()
	fmt.Println(buf.String(), l.used)
	t := tabwriter.NewWriter(&l, 1, 1, 1, ' ', 0)
	fmt.Fprintln(t, "a\tb")
	t.Flush()
	fmt.Println(buf.String(), l.used)
	bw := bufio.NewWriter(&l)
	bw.WriteString("zz")
	bw.Flush()
	fmt.Println(buf.String(), l.used)
	r := &rd{r: strings.NewReader("aGVsbG8=")}
	x, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, r))
	fmt.Println(string(x), err, r.n)
	r = &rd{r: strings.NewReader("6869")}
	x, err = io.ReadAll(hex.NewDecoder(r))
	fmt.Println(string(x), err, r.n)
}
