package main

import (
	"fmt"
	"io"
	"time"

	"github.com/podhmo/minigo/testdata/difffuzz/cmp_imported_alias/q"
	"github.com/podhmo/minigo/testdata/difffuzz/cmp_imported_alias/r"
)

// An imported alias is its target: comparing an operand of type
// `r.Value` (= any) with a *r.B is an interface comparison, not a
// mismatch of two named types.

type localValue = r.Value
type localReader = q.Reader
type defined r.Value

func value(b *r.B) r.Value         { return b }
func chained(b *r.B) r.Chained     { return b }
func qany(b *r.B) r.QAny           { return b }
func qreader(b *r.B) r.QReader     { return b }
func qnamed(b *r.B) r.QNamed       { return b }
func wrapped(b *r.B) r.Wrapped     { return b }
func direct(b *r.B) q.Any          { return b }
func reader(b *r.B) q.Reader       { return b }
func local(b *r.B) localValue      { return b }
func localRd(b *r.B) localReader   { return b }
func def(b *r.B) defined           { return b }
func errEOF() r.Err                { return io.EOF }
func second() r.Duration           { return time.Second }
func secondAgain() r.DurationAgain { return time.Second }
func three() r.Int                 { return 3 }
func ptr(b *r.B) r.PB              { return b }
func ptrAlias(b *r.B) *r.AB        { return b }

type list struct{ xs []r.Value }

func (l *list) get(i int) r.Value { return l.xs[i] }

func main() {
	b, other := &r.B{N: 1}, &r.B{N: 1}

	fmt.Println("value", b == value(b), value(b) == b, b == value(other), b != value(nil))
	fmt.Println("chained", b == chained(b), b == qany(b), b == qreader(b))
	fmt.Println("defined", b == qnamed(b), b == wrapped(b), b == def(b))
	fmt.Println("direct", b == direct(b), b == reader(b), b == local(b), b == localRd(b))
	fmt.Println("ifaces", value(b) == qany(b), qreader(b) == value(b))
	fmt.Println("error", errEOF() == io.EOF, errEOF() == nil)

	l := &list{xs: []r.Value{nil, b, 3}}
	n := 3
	fmt.Println("method", b == l.get(1), l.get(0) == b, l.get(2) == n)
	switch b {
	case l.get(0):
		fmt.Println("nil")
	case l.get(1):
		fmt.Println("switch")
	}

	fmt.Println("int", three() == n, three() == len("abc"), l.get(2) == three())
	fmt.Println("duration", second() == time.Second, second() == secondAgain(), second() != 0)
	fmt.Println("pointer", ptr(b) == b, ptrAlias(b) == b, ptr(b) == ptrAlias(other))
	v, dur := value(b), second()
	anyPtr, durPtr := r.Any2(&v), r.Dur2(&dur)
	fmt.Println("nested", anyPtr == &v, durPtr == &dur, &b == &other)
	fmt.Println("struct", r.AB{N: 1} == r.B{N: 1}, r.Ints(nil) == nil)
}
