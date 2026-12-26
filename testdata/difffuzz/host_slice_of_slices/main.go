// A net.Buffers assigned or converted from a [][]byte shares its elements:
// WriteTo and Read consume the script slice.
package main

import (
	"bytes"
	"fmt"
	"io"
	"net"
)

type short struct{ n int }

// Write takes at most n bytes, so a WriteTo stops inside a buffer.
func (w *short) Write(p []byte) (int, error) {
	if len(p) > w.n {
		p = p[:w.n]
		w.n = 0
		return len(p), io.ErrShortWrite
	}
	w.n -= len(p)
	return len(p), nil
}

// zero covers a nil, made and literal net.Buffers.
func zero() {
	var out bytes.Buffer
	var b net.Buffers
	fmt.Println(b == nil, len(b))
	b = append(b, []byte("q"))
	n, err := b.WriteTo(&out)
	fmt.Println(n, err, len(b), b == nil)
	p := new(net.Buffers)
	*p = append(*p, []byte("p"))
	n, err = p.WriteTo(&out)
	fmt.Println(n, err, len(*p))
	m := make(net.Buffers, 1, 2)
	m[0] = []byte("mm")
	n, err = m.WriteTo(&out)
	fmt.Println(n, err, len(m))
	s := struct{ B net.Buffers }{B: [][]byte{[]byte("ss")}}
	n, err = s.B.WriteTo(&out)
	fmt.Println(n, err, len(s.B), out.String())
	b = nil
	fmt.Println(b == nil, cap(b))
	lit := net.Buffers{[]byte("old"), []byte("kept")}
	var plain [][]byte = lit
	plain[0] = []byte("new")
	n, err = lit.WriteTo(&out)
	fmt.Println(n, err, out.String(), plain[1] == nil)
}

func main() {
	src := [][]byte{[]byte("ab"), []byte("zz")}
	var b net.Buffers = src
	b[0][0] = 'x'
	fmt.Println(string(src[0]), len(b))
	b[1] = []byte("yy")
	fmt.Println(string(src[1]))
	var out bytes.Buffer
	n, err := b.WriteTo(&out)
	fmt.Println(n, err, out.String(), len(b), len(src), src[0] == nil, src[1] == nil)

	src = [][]byte{[]byte("abc"), []byte("def"), []byte("ghi")}
	keep := src[1]
	b = net.Buffers(src)
	n, err = b.WriteTo(&short{4})
	fmt.Println(n, err, len(b), fmt.Sprintf("%s", b))
	b[0][0] = 'E'
	fmt.Println(string(keep), src[0] == nil, string(src[1]))
	p := make([]byte, 3)
	k, err := b.Read(p)
	fmt.Println(k, err, string(p), len(b))
	fmt.Printf("%T %s %v\n", b, b, b == nil)
	rest, err := io.ReadAll(&b)
	fmt.Println(string(rest), err, len(b))

	var plain [][]byte = net.Buffers{[]byte("q")}
	fmt.Println(len(plain), string(plain[0]))
	fmt.Printf("%T %T\n", b[:0], append(b[:0], nil))
	parts := net.Buffers([][]byte{[]byte("a"), []byte("b"), []byte("c")})
	parts = append(parts[:1], parts[2:]...)
	fmt.Printf("%T %s\n", parts, parts)
	b = append(b, []byte("new"), nil)
	fmt.Println(len(b), b[1] == nil, string(b[0]))

	fmt.Println(string(bytes.Join(b, []byte("-"))))
	zero()
}
