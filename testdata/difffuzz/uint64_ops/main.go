// Arithmetic, comparisons, shifts and conversions of the 64-bit unsigned
// types and of narrow integers around the values where a signed or a wider
// reading would differ.
package main

import "fmt"

type flags uint64
type level int8

const top = 1 << 63

//go:noinline
func id[T any](x T) T { return x }

func main() {
	big := id(uint64(1<<63 + 5))
	small := id(uint64(7))
	fmt.Println(big+small, small-big, big*3, big/small, big%small)
	fmt.Println(big&15, big|2, big^small, big&^1, big > small, big >= top, small < top, big == top+5, big != 1)
	fmt.Println(big/3, big%10, 100/small, top/small, top%small, big-top)
	fmt.Println(big>>1, big<<1, big>>63, big>>64, small<<61, small<<id(uint(70)))

	max := ^uint64(0)
	fmt.Println(max, max+1, max/2, max > big, max == 1<<64-1, float64(max), int64(max), uint32(max))

	var u uint = 3
	var p uintptr = 5
	fmt.Println(u-4 > 100, p-6 > 100, u<<62, p>>1, -u > u)

	f := flags(1<<63 | 1)
	fmt.Println(f>>1, f&1, f|6, f/2, f > 1, fmt.Sprintf("%T %T", f<<1, f+1))

	l := level(100)
	fmt.Println(l<<1, l+l, l>>3, -l>>3, fmt.Sprintf("%T", l<<1))

	var b byte = 200
	n := -9
	fmt.Println(b<<1, b>>3, b+100, n<<2, n>>1, n>>70, n<<70, 1<<b>>b)
	fmt.Println(uint64(n), uint8(n), int8(b), uint16(n), int32(max>>1), rune(b), uint(n) > 1, uintptr(small), int(b), int64(l))
	fmt.Printf("%T %T %T %T\n", uint64(small), int(small), int64(n), byte(n))

	var x any = uint64(n)
	y, ok := x.(uint64)
	fmt.Println(y, ok, x == any(uint64(n)), x == any(big), uint64(n) == max-8, max-8 == uint64(n))

	defer func() { fmt.Println("recovered:", recover()) }()
	count := id(-1)
	fmt.Println(small << count)
}
