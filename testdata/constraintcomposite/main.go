package main

import clib "github.com/podhmo/minigo/testdata/constraintcomposite/lib"

// The caller's N is deliberately different from clib.N. A constraint
// declared in lib must resolve N in lib's file, not in the caller's.
type N int

type WrongS []N

type BC chan clib.N

type RC <-chan clib.N

type AN = []clib.N

func Positive() int {
	var s clib.S
	_ = clib.TildeN(s)          // S's underlying type is exactly []clib.N
	_ = clib.ExactN([]clib.N{}) // the exact anonymous type itself satisfies []N

	_ = clib.ExactFunc(func(clib.N) {})

	var an AN
	_ = clib.ExactN(an) // an alias is the unnamed type it denotes

	var bc BC
	var rc RC
	_ = clib.TildeChan(bc)
	_ = clib.TildeRecvChan(rc)

	if clib.First[clib.S, clib.N](clib.S{2}) != 2 { // fully bound []E
		return 1
	}
	if clib.First[clib.S](clib.S{3}) != 3 { // E is inferred after S is checked
		return 1
	}
	return 7
}

func WrongTildeNamed() int {
	return len(clib.TildeN(WrongS{}))
}

func WrongTildeAnon() int {
	return len(clib.TildeN([]N{}))
}

func WrongExactAnon() int {
	return len(clib.ExactN([]N{}))
}

func WrongExactFunc() int {
	clib.ExactFunc(func(N) {})
	return 0
}

func ExactNamed() int {
	var s clib.S
	return len(clib.ExactN(s))
}

func TildeInt() int {
	var s clib.S
	return len(clib.TildeInt(s))
}

func FullyBoundTildeInt() int {
	return int(clib.First[clib.S, int](clib.S{3}))
}

func ChanBidirectionalAsRecv() int {
	var c BC
	clib.TildeRecvChan(c)
	return 0
}

func ChanRecvAsBidirectional() int {
	var c RC
	clib.TildeChan(c)
	return 0
}

func main() {}
