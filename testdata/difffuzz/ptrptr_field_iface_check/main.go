package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
)

type S struct {
	b  *bytes.Buffer
	in *In
}
type In struct{}

func (in *In) Write(p []byte) (int, error) { return len(p), nil }

type E struct{}

func (e *E) Error() string { return "E" }

func main() {
	s := S{&bytes.Buffer{}, &In{}}
	ps := &s
	l := []*In{{}}
	lb := []*bytes.Buffer{{}}
	var np *In
	for i, x := range []any{&s.b, s.b, &s.in, s.in, &ps.in, &l[0], l[0], &lb[0], lb[0], &np, np} {
		_, ok := x.(io.Writer)
		fmt.Printf("%d %T %v\n", i, x, ok)
	}
	var err error = fmt.Errorf("w: %w", &E{})
	var e *E
	fmt.Println(errors.As(err, &e), e)
	pe := &e
	_, ok := any(pe).(error)
	fmt.Println(ok, *pe)
	fmt.Printf("%v\n", *pe)
}
