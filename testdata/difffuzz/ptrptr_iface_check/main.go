package main

import (
	"bytes"
	"fmt"
	"io"
	"time"
)

type S struct{ n int }

func (s S) String() string             { return "S" }
func (s *S) Write([]byte) (int, error) { return 0, nil }

func main() {
	tm := time.Date(2019, 4, 24, 12, 23, 34, 0, time.UTC)
	ptm := &tm
	pptm := &ptm
	d := time.Second
	pd := &d
	s := S{}
	ps := &s
	b := &bytes.Buffer{}
	var bb bytes.Buffer
	pbb := &bb
	u := time.UTC
	for i, x := range []any{tm, ptm, &ptm, &pptm, d, pd, &pd, s, ps, &ps, b, &b, pbb, &pbb, u, &u} {
		_, ok := x.(fmt.Stringer)
		_, w := x.(io.Writer)
		var k string
		switch x.(type) {
		case fmt.Stringer:
			k = "stringer"
		case io.Writer:
			k = "writer"
		}
		fmt.Printf("%d %T %v %v %s\n", i, x, ok, w, k)
	}
}
