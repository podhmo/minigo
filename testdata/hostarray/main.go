package main

import (
	"example.com/hostarray"
	"time"
)

func ArrAssert() bool {
	a := hostarray.Pair()
	var x any = a
	_, ok := x.([2]time.Duration)
	_, badLen := x.([3]time.Duration)
	_, badSlice := x.([]time.Duration)
	return ok && !badLen && !badSlice
}

func zeroOf[T any](x T) T {
	var z T
	return z
}

func GenericNamedZero() int {
	z := zeroOf(hostarray.Named())
	return z.Total()
}
