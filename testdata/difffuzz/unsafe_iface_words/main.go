package main

import (
	"errors"
	"fmt"
	"time"
	"unsafe"
)

type S struct{ A int }
type I interface{ Error() string }
type E struct{ tab, data uintptr }
type D struct{}

func (*D) Error() string  { return "d" }
func isNil(v any) bool    { return (*[2]uintptr)(unsafe.Pointer(&v))[1] == 0 }
func isNil2(v any) bool   { return (*E)(unsafe.Pointer(&v)).data == 0 }
func isNil3(v any) bool   { e := (*E)(unsafe.Pointer(&v)); return e.tab == 0 || e.data == 0 }
func isNil4(v any) bool   { return (*[2]unsafe.Pointer)(unsafe.Pointer(&v))[1] == nil }
func isNilE(v error) bool { return (*[2]uintptr)(unsafe.Pointer(&v))[1] == 0 }
func typ(v any) uintptr   { return (*[2]uintptr)(unsafe.Pointer(&v))[0] }
func main() {
	var p *S
	var m map[string]int
	var c chan int
	var f func()
	var s []int
	var e error
	var d *D
	var t *time.Time
	var up unsafe.Pointer
	for i, v := range []any{nil, p, m, c, f, s, e, d, t, up, 0, "", 1, "a", S{}, &S{}, map[string]int{}, make(chan int), func() {}, []int{}, errors.New("x"), time.Now(), &time.Time{}, struct{}{}, false, 0.0, [0]int{}, time.Second} {
		fmt.Println(i, isNil(v), isNil2(v), isNil3(v), isNil4(v), typ(v) == 0)
	}
	fmt.Println(isNilE(nil), isNilE(d), isNilE(&D{}), isNilE(errors.New("x")))
	fmt.Println(typ(1) == typ(2), typ(1) == typ("a"), typ(S{}) == typ(&S{}), typ(p) == typ(&S{}))
	x := &S{3}
	var a any = x
	fmt.Println((*[2]uintptr)(unsafe.Pointer(&a))[1] == uintptr(unsafe.Pointer(x)))
}
