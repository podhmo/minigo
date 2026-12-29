package main

import (
	"bytes"
	"fmt"
	"io"
	"strings"
)

func mk[T any](n int) []T        { return make([]T, n) }
func mkc[S ~[]T, T any](n int) S { return make(S, n, 2*n) }
func zero[T any](n int) []T {
	var z []T
	for range n {
		var t T
		z = append(z, t)
	}
	return z
}

type bs []byte

func main() {
	for _, x := range [][]byte{mk[byte](10), mkc[[]byte](10), mkc[bs](10), zero[byte](10)} {
		b := bytes.NewBuffer(x[:0])
		b.WriteByte('q')
		fmt.Println(x[0], b.Cap() >= 10, len(x), cap(x) >= 10)
		n, err := io.ReadFull(strings.NewReader("hello world"), x)
		fmt.Println(n, err, string(x))
	}
}
