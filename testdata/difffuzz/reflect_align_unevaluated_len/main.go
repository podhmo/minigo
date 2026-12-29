package main

import (
	"fmt"
	"reflect"
	"unsafe"
)

type A [unsafe.Sizeof(int16(0))]int16
type S struct {
	b byte
	a A
}
type P [unsafe.Sizeof(int16(0))]*int

func main() {
	fmt.Println(reflect.TypeFor[A]().Align())
	fmt.Println(reflect.TypeFor[S]().Align())
	fmt.Println(reflect.TypeFor[S]().Field(1).Offset)
	fmt.Println(reflect.TypeFor[P]().Align())
}
