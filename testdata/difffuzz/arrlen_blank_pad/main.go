package main

import (
	"fmt"
	"reflect"
	"unsafe"
)

const Size = 64

type P struct {
	_ [Size]byte
	a [Size - 8]uint16
}

func main() {
	t := reflect.TypeOf(P{})
	fmt.Println(t.Field(1).Type.Len(), t.Field(0).Type, unsafe.Sizeof(P{}), t.Size())
	fmt.Printf("%v\n", len(P{}.a))
}
