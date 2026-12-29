package builtinbench

import "slices"

const calls = 1000

func LenCalls() int {
	s := "abcdefghijklmnopqrstuvwxyz"
	n := 0
	for i := 0; i < calls; i++ {
		n += len(s)
	}
	return n
}

func AppendCalls() int {
	xs := make([]byte, 0, calls)
	for i := 0; i < calls; i++ {
		xs = append(xs, byte(i))
	}
	return len(xs)
}

func CallbackCalls() int {
	xs := []int{1}
	n := 0
	for i := 0; i < calls; i++ {
		if slices.ContainsFunc(xs, func(x int) bool { return x == 1 }) {
			n++
		}
	}
	return n
}
