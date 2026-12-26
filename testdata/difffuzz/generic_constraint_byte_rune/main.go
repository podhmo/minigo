package main

import (
	"cmp"
	"fmt"
	"slices"
)

type num interface{ ~uint8 | ~int32 }

type exact interface{ byte | rune }

type letter byte

func add[T num](a, b T) T { return a + b }

func pick[T exact](a, b T) T { return max(a, b) }

func one[T uint8](a T) T { return a }

func less(x, y []byte) int { return cmp.Compare(x[0], y[0]) }

func lessRunes(x, y []rune) int { return slices.Compare(x, y) }

func sorted[S ~[]E, E cmp.Ordered](s S) S { slices.Sort(s); return s }

// byte and rune satisfy a constraint that lists uint8 and int32, and the
// other way around.
func main() {
	fmt.Println(less([]byte("a"), []byte("b")), lessRunes([]rune("b"), []rune("a")))
	fmt.Println(cmp.Compare[byte](1, 2), cmp.Compare[rune]('x', 'x'))
	fmt.Println(add("a"[0], 1), add('a', 1), add(letter('a'), 1), add[byte](1, 2))
	fmt.Println(pick(uint8(1), 2), pick(int32(3), 2), one(byte(4)), one("a"[0]))
	fmt.Println(string(sorted([]byte("cab"))), string(sorted([]rune("cab"))))
	bs := []byte("zy")
	fmt.Printf("%T %T\n", min(bs[0], bs[1]), add(bs[0], bs[1]))
}
