package main

import (
	"bytes"
	"fmt"
	"unsafe"
)

func eq(a, b []rune) bool {
	x := unsafe.Slice((*byte)(unsafe.Pointer(&a[0])), len(a)*4)
	y := unsafe.Slice((*byte)(unsafe.Pointer(&b[0])), len(b)*4)
	return bytes.Equal(x, y)
}

func words(b []byte) (sum uint64) {
	w := unsafe.Slice((*uint32)(unsafe.Pointer(&b[4])), 2)
	for _, v := range w {
		sum = sum<<8 + uint64(v)
	}
	return sum + uint64(w[1])
}

func numbers() {
	fs := []float32{1, -2.5}
	bits := unsafe.Slice((*uint32)(unsafe.Pointer(&fs[0])), 2)
	fmt.Printf("%#x %T\n", bits[1], bits[0])
	i16 := []int16{-1, 2, -3}
	b := unsafe.Slice((*byte)(unsafe.Pointer(&i16[0])), 6)
	for i, v := range b {
		fmt.Print(i, ":", v, " ")
	}
	fmt.Println()
}

func main() {
	in := []rune("hello wörld")
	fmt.Println(eq(in[2:5], []rune("llo")), eq(in, in), eq(in[2:4], []rune("lx")))
	fmt.Println(string(unsafe.Slice((*byte)(unsafe.Pointer(&in[7])), 1)), len(unsafe.Slice((*uint16)(unsafe.Pointer(&in[0])), 4)))
	fmt.Println(words([]byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11}))
	numbers()
	// the same type under the pointer: the slice shares the memory
	bs := []byte("abc")
	same := unsafe.Slice((*byte)(unsafe.Pointer(&bs[1])), 2)
	same[0] = 'X'
	fmt.Println(string(bs))
}
