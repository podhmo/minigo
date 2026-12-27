package main

import "fmt"

func W[T any, S ~[]T](c S, f func(T) string) S { return c }
func C[T any, S ~[]T](cs ...S) S               { return cs[0] }
func main() {
	type User struct{ Name string }
	type my []string
	a := my{"x"}
	for i := 0; i < 1; i++ {
		func() { type U struct{ N int }; var in []U; fmt.Println(W(in, func(u U) string { return "" })) }()
	}
	var in []User
	w := func(u User) string { return u.Name }
	fmt.Println(W(in, w))
	tt := struct{ in []User }{in}
	func() { fmt.Println(W(tt.in, w)) }()
	fmt.Printf("%T\n", C(a))
	fmt.Printf("%T\n", C([]my{a}...))
}
