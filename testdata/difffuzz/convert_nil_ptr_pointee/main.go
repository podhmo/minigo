package main

import "fmt"

type box[T any] struct{ x int }
type M = box[int]
type optM M

type P struct{ x int }
type optP P

type I int
type J I

type L []int
type K []int

func fromM(v *M) any { return (*optM)(v) }
func fromP(v *P) any { return (*optP)(v) }

func zero[T any](f func(T) any) any {
	var z T
	return f(z)
}

// A nil *A converts to *B when A and B have the same underlying type, as
// a non-nil *A does.
func main() {
	fmt.Printf("%T %T\n", fromM(&M{1}), fromP(&P{1}))
	fmt.Printf("%T %T\n", fromM(nil), fromP(nil))
	var p *P
	var m *M
	fmt.Printf("%T %T\n", fromM(m), fromP(p))
	fmt.Printf("%T %T\n", zero(fromM), zero(fromP))
	fmt.Println(fromM(m).(*optM) == nil, (*M)(fromM(&M{3}).(*optM)).x)
	var i *I
	var l *L
	fmt.Println((*J)(i) == nil, (*int)(i) == nil, (*K)(l) == nil, (*[]int)(l) == nil)
}
