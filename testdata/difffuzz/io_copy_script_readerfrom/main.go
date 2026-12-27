// io.Copy uses the ReadFrom and WriteTo methods of script types, and the
// address of a host package's variable assigns to that variable.
package main

import (
	"fmt"
	"io"
	"os"
	"reflect"
	"time"
)

type G struct{ t time.Time }

func get[T any](m map[string]any) T {
	if v, ok := m["x"].(T); ok {
		return v
	}
	var z T
	return z
}
func (g *G) T() time.Time { return get[time.Time](nil) }

func isZero(i any) bool {
	return reflect.DeepEqual(i, reflect.Zero(reflect.TypeOf(i)).Interface())
}
func swap[T any](p *T, v T) (undo func()) {
	old := *p
	*p = v
	return func() { *p = old }
}

type RF struct{ io.Writer }

func (r RF) ReadFrom(x io.Reader) (int64, error) { fmt.Println("ReadFrom"); return 7, nil }

type WT struct{ io.Reader }

func (r WT) WriteTo(x io.Writer) (int64, error) { fmt.Println("WriteTo"); return 8, nil }

type slow struct{ n int }

func (s *slow) Read(p []byte) (int, error) {
	if s.n == 0 {
		return 0, io.EOF
	}
	s.n--
	p[0] = 'x'
	return 1, nil
}

func main() {
	fmt.Println(isZero((&G{}).T()), isZero(time.Time{}), isZero(get[time.Time](nil)), isZero(time.Now()))
	var tt time.Time
	fmt.Println(isZero(tt), (&G{}).T() == tt)
	n, err := io.Copy(RF{os.Stdout}, &slow{3})
	fmt.Println(n, err)
	n, err = io.Copy(os.Stdout, WT{&slow{3}})
	fmt.Println(n, err)
	n, err = io.CopyBuffer(RF{os.Stdout}, &slow{3}, make([]byte, 10))
	fmt.Println(n, err)
	n, err = io.CopyN(RF{os.Stdout}, &slow{3}, 2)
	fmt.Println(n, err)
	n, err = io.Copy(os.Stdout, &slow{3})
	fmt.Println(n, err)
	undo := swap(&os.Stderr, os.Stdout)
	fmt.Fprintln(os.Stderr, "to stdout")
	undo()
	fmt.Println(os.Stderr != os.Stdout)
}
