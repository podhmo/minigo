// An alias of an instantiated generic type infers all type parameters.
package main

import (
	"fmt"
	"time"
)

type Cmd struct{}

func (c *Cmd) TS(s string) time.Time { return time.Time{} }
func (c *Cmd) I(s string) int        { return 1 }

type VC[T, C any] interface{ Create(T, *T, C) string }
type FB[T, C any, V VC[T, C]] struct {
	Val T
	Cfg C
}
type TC struct{ L []string }
type TV struct{ t *time.Time }
type NC struct{}
type iv struct{}

func (iv) Create(a int, b *int, c NC) string { return "" }

func (TV) Create(a time.Time, b *time.Time, c TC) string { return "" }

type TF = FB[time.Time, TC, TV]
type IF = FB[int, NC, iv]

func run[T, C any, V VC[T, C]](b FB[T, C, V], get func(*Cmd, string) T, s string, a T) func() {
	return func() { fmt.Printf("%T %v\n", b, get(&Cmd{}, "")) }
}

func main() {
	date := func(y int) time.Time { return time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC) }
	dates := TF{Cfg: TC{L: []string{"x"}}}
	run(TF{}, (*Cmd).TS, "", date(1))()
	v := IF{}
	run(v, (*Cmd).I, "", 1)()
	run(IF{}, (*Cmd).I, "", 1)()
	run(dates, (*Cmd).TS, "", date(1))()
}
