package main

import (
	"fmt"
	"strconv"
	"time"
	"unsafe"
)

type N interface{ Name() string }
type S string

func (s S) Name() string { return string(s) }

type T struct {
	A int
	D time.Duration
	S S
}
type Any interface{}
type AS []Any
type AM map[string]Any

func main() {
	d := 3 * time.Second
	p := (*int64)(unsafe.Pointer(&d))
	fmt.Printf("%T %v\n", *p, *p)
	*p = 5
	fmt.Println(d, *p)
	t := T{1, 7, "x"}
	q := (*int64)(unsafe.Pointer(&t.D))
	fmt.Printf("%T %v\n", *q, *q)
	fmt.Println(string(strconv.AppendInt(nil, *(*int64)(unsafe.Pointer(uintptr(unsafe.Pointer(&t)) + 8)), 10)))
	*q = 9
	fmt.Println(t, t.D)
	s := (*string)(unsafe.Pointer(&t.S))
	fmt.Printf("%T %v\n", *s, *s)
	*s = "new"
	fmt.Println(t.S.Name())
	x := []any{1, "a"}
	a := *(*AS)(unsafe.Pointer(&x))
	a[0] = "z"
	fmt.Printf("%T %v %v\n", a, a, x)
	m := map[string]any{"k": 1}
	am := *(*AM)(unsafe.Pointer(&m))
	am["j"] = 2
	fmt.Printf("%T %v %v\n", am, am, m)
}
