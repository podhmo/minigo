// math/bits over edge values.
package main

import (
	"fmt"
	"math/bits"
)

type W uint64

func main() {
	xs := []uint64{0, 1, 0x80, 1<<32 - 1, 1<<64 - 1}
	for _, x := range xs {
		for _, y := range xs {
			for c := range uint64(2) {
				a, b := bits.Add64(x, y, c)
				d, e := bits.Sub64(x, y, c)
				f, g := bits.Mul64(x, y)
				fmt.Println(a, b, d, e, f, g)
				i, j := bits.Add(uint(x), uint(y), uint(c))
				k, l := bits.Sub(uint(x), uint(y), uint(c))
				m, n := bits.Mul(uint(x), uint(y))
				fmt.Println(i, j, k, l, m, n)
				o, p := bits.Add32(uint32(x), uint32(y), uint32(c))
				q, r := bits.Sub32(uint32(x), uint32(y), uint32(c))
				s, t := bits.Mul32(uint32(x), uint32(y))
				fmt.Println(o, p, q, r, s, t)
			}
		}
		fmt.Println(bits.Len(uint(x)), bits.Len8(uint8(x)), bits.Len16(uint16(x)), bits.Len32(uint32(x)), bits.Len64(x))
		fmt.Println(bits.TrailingZeros(uint(x)), bits.TrailingZeros8(uint8(x)), bits.TrailingZeros16(uint16(x)), bits.TrailingZeros32(uint32(x)), bits.TrailingZeros64(x))
		fmt.Println(bits.LeadingZeros(uint(x)), bits.LeadingZeros8(uint8(x)), bits.LeadingZeros16(uint16(x)), bits.LeadingZeros32(uint32(x)), bits.LeadingZeros64(x))
		fmt.Println(bits.OnesCount(uint(x)), bits.OnesCount8(uint8(x)), bits.OnesCount16(uint16(x)), bits.OnesCount32(uint32(x)), bits.OnesCount64(x))
		for _, k := range []int{0, 1, 7, 31, 64, 65, -1, -9} {
			fmt.Println(bits.RotateLeft(uint(x), k), bits.RotateLeft8(uint8(x), k), bits.RotateLeft16(uint16(x), k), bits.RotateLeft32(uint32(x), k), bits.RotateLeft64(x, k))
		}
		fmt.Println(bits.Reverse(uint(x)), bits.Reverse8(uint8(x)), bits.Reverse16(uint16(x)), bits.Reverse32(uint32(x)), bits.Reverse64(x))
		fmt.Println(bits.ReverseBytes(uint(x)), bits.ReverseBytes16(uint16(x)), bits.ReverseBytes32(uint32(x)), bits.ReverseBytes64(x))
	}
	fmt.Println(bits.Len64(1<<64 - 1))
	f := bits.Mul64
	h, l := f(1<<63, 6)
	fmt.Printf("%T %T %v %v %T\n", h, l, h, l, bits.RotateLeft32)
	var anyv any = bits.RotateLeft8(0x81, 1)
	fmt.Printf("%T %v\n", anyv, anyv)
	_, ok := anyv.(uint8)
	fmt.Println(ok, W(h)+1, -bits.RotateLeft32(1, 31)/3)
	defer bits.Len(3)
	fs := map[string]func(uint) int{"len": bits.Len, "ones": bits.OnesCount}
	fmt.Println(fs["len"](9), fs["ones"](9))
}
