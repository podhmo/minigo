package main

import (
	"fmt"
	"unsafe"
)

type level uint8
type off int32
type big uint64

type empty struct{}
type inner struct {
	a uint8
	b uint32
	c empty
}
type outer struct {
	x  bool
	in inner
	c  complex64
	e  [0]int64
}
type ptrs struct {
	n uint16
	s string
}
type nums struct{ a, b uint32 }

func try(name string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println(name, "panic:", r)
		}
	}()
	f()
}

func grow[T any](name string) {
	var s []T
	var z T
	last := -1
	for i := 0; i < 40; i++ {
		s = append(s, z)
		if cap(s) != last {
			last = cap(s)
			fmt.Print(name, " ", last, " ")
		}
	}
	fmt.Println()
}

func two() (int, level) { return 7, 200 }

func main() {
	// arithmetic of sized integers wraps, with constants on either side
	var u8 uint8 = 250
	var i8 int8 = -128
	var u16 uint16 = 65535
	var i16 int16 = 32767
	var u32 uint32 = 4294967295
	var r rune = 'z'
	fmt.Println(u8+10, 5-u8, u8*u8, u8/7, u8%7, 255-u8, u8^0xff, u8&^3)
	fmt.Println(i8-1, -1*i8, i8/-1, i8%-1, i8*i8, 1|i8, 127&i8)
	fmt.Println(u16+1, u16*u16, i16+1, i16*i16, 0-u16)
	fmt.Println(u32+1, u32*u32, u32/2, 1-u32, u32^1)
	fmt.Println(r+1, 'a' <= r, r <= 'z', 'z' == r, r != 'z', string(r-1))
	var u64 uint64 = 1<<64 - 1
	var up uintptr = 1<<63 + 1
	var u uint = 1<<64 - 1
	fmt.Println(u64 > 1, u64/3, 1 < u64, up > 5, up%10, u >= 1<<63, u+1)
	var i64 int64 = -1 << 63
	fmt.Println(i64-1, i64 < 0, i64/-1, 0 > i64)

	l, o, b := level(3), off(-5), big(1<<63)
	l2, o2 := l-4, 10*o
	fmt.Printf("%T %v %T %v %v %v %v\n", l2, l2, o2, o2, b > 7, 7 < b, b/2)
	fmt.Println(l == 3, 3.0 == l, l != 1e1, l < 200, 'a' > l)

	zero, zl := uint8(0), level(0)
	try("u8/0", func() { fmt.Println(u8 / zero) })
	try("level%0", func() { fmt.Println(5 % zl) })

	// stores: tags and zero values
	var a any = l
	_, isLevel := a.(level)
	_, isByte := a.(uint8)
	fmt.Println(isLevel, isByte)
	var st struct {
		l level
		s string
		f float32
		n int64
		b bool
		r rune
		p uintptr
	}
	fmt.Printf("%T %T %T %T %T %T %T %+v\n", st.l, st.s, st.f, st.n, st.b, st.r, st.p, st)
	st.l, st.s, st.f = 9, "x", 0.1
	st.l += 250
	fmt.Println(st.l, st.f == 0.1, float64(st.f) == 0.1)

	// tuple assignments of one to five targets
	xs := []int{1, 2, 3, 4, 5}
	i, j := 0, 4
	i, xs[i] = 2, 9
	xs[i], xs[j] = xs[j], xs[i]
	xs[0], xs[1], xs[2] = xs[1], xs[2], xs[0]
	xs[0], xs[1], xs[2], xs[3], xs[4] = xs[4], xs[3], xs[2], xs[1], xs[0]
	fmt.Println(i, j, xs)
	arr := [2]int{1, 2}
	brr := [2]int{3, 4}
	arr, brr = brr, arr
	n, lv := two()
	n, lv = two()
	fmt.Println(arr, brr, n, lv+100)

	// indexing with identifiers
	m := map[level]string{3: "three"}
	table := []inner{{a: 1}, {a: 2}}
	word, k := "héllo", 1
	fmt.Println(m[l], m[l2] == "", table[k].a, word[k], word[k] == 'h', word[k] > 0x7f)
	try("index", func() { k = 5; fmt.Println(table[k]) })
	try("string index", func() { k = 50; fmt.Println(word[k]) })

	// layout, and the capacity append picks from it
	fmt.Println(unsafe.Sizeof(inner{}), unsafe.Sizeof(outer{}), unsafe.Alignof(outer{}), unsafe.Offsetof(outer{}.c), unsafe.Offsetof(outer{}.e))
	fmt.Println(unsafe.Sizeof([3]inner{}), unsafe.Sizeof(ptrs{}), unsafe.Sizeof(empty{}), unsafe.Sizeof(complex64(0)), unsafe.Alignof(complex64(0)))
	grow[inner]("inner")
	grow[outer]("outer")
	grow[ptrs]("ptrs")
	grow[nums]("nums")
	grow[complex64]("complex64")
	grow[*int]("ptr")
	grow[[3]uint16]("arr")
	grow[any]("any")
}
