package main

import "fmt"

type Num interface{ ~int | ~float64 }
type abser[T Num] interface {
	~struct{ Value T }
	Abs() T
	Val() T
}

func absDiff[T Num, U abser[T]](a, b U) T { return a.Val() - b.Val() }

type A[T Num] struct{ Value T }

func (a A[T]) Abs() T   { return a.Value }
func (a A[T]) Val() T   { return a.Value }
func D[T Num](a, b T) T { return absDiff(A[T]{a}, A[T]{b}) }
func main()             { fmt.Println(D(5, 3), D(1.5, 1.0)) }
