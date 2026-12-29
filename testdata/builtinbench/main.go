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

func AppendConstCalls() int {
	xs := make([]byte, 0, calls)
	for i := 0; i < calls; i++ {
		xs = append(xs, 'x')
	}
	return len(xs)
}

func AppendMultiCalls() int {
	xs := make([]byte, 0, calls*4)
	for i := 0; i < calls; i++ {
		xs = append(xs, 'a', 'b', 'c', byte(i))
	}
	return len(xs)
}

func AppendSpreadCalls() int {
	seed := []byte{'a', 'b', 'c', 'd'}
	xs := make([]byte, 0, calls*len(seed))
	for i := 0; i < calls; i++ {
		xs = append(xs, seed...)
	}
	return len(xs)
}

func AppendLargeSpreadCalls() int {
	seed := []byte("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789+/")
	xs := make([]byte, 0, calls*len(seed))
	for i := 0; i < calls; i++ {
		xs = append(xs, seed...)
	}
	return len(xs)
}

type namedBytes []byte

func AppendNamedSliceCalls() int {
	xs := make(namedBytes, 0, calls)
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
