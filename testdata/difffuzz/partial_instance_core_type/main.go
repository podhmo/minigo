package main

import "fmt"

type ptrTo[T any] interface {
	*T
	Set(int)
}
type box struct{ n int }

func (b *box) Set(n int) { b.n = n }

type list[T any, P ptrTo[T]] []T

func (l list[T, P]) fill() {
	for i := range l {
		var p P = &l[i]
		p.Set(i + 1)
	}
}
func Values[T any, P ptrTo[T]](v []T) fmt.Stringer { return str(fmt.Sprintf("%T", list[T, P](v))) }

type str string

func (s str) String() string        { return string(s) }
func Fill[T any, P ptrTo[T]](v []T) { list[T, P](v).fill() }
func main() {
	v := make([]box, 3)
	Fill[box](v)
	fmt.Println(v)
	Fill(v)
	fmt.Println(v, len(Values[box](nil).String()) > 0)
}
