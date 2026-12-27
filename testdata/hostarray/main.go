package main

import (
	"example.com/hostarray"
	"time"
)

func ArrAssert() bool {
	a := hostarray.Pair()
	var x any = a
	_, ok := x.([2]time.Duration)
	return ok
}

func zeroOf[T any](x T) T {
	var z T
	return z
}

func GenericNamedZero() int {
	z := zeroOf(hostarray.Named())
	return z.Total()
}
