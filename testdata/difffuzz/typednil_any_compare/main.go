package main

import "fmt"

func Nil[T any]() *T                    { return nil }
func eq(a, b any) bool                  { return a == b }
func NE(t int, a, b any, m ...any) bool { return a != b }

type A struct{ t int }

func (a *A) NE(x, y any, m ...any) bool {
	if x == nil || y == nil {
		return x == y
	}
	return false
}
func main() {
	n := Nil[float64]()
	s := Nil[string]()
	fmt.Println(eq(nil, n), eq(n, s), eq(n, n), NE(1, nil, n))
	is := &A{}
	fmt.Println(is.NE(nil, n), is.NE(nil, s))
	fmt.Printf("%T %T\n", n, Nil[A]())
	var e *float64
	fmt.Println(eq(e, n))
}
