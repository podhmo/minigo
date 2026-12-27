package main

import (
	"fmt"
	"reflect"
)

type a struct {
	e [reflect.UnsafePointer + 1]int
}
type b struct{ e [reflect.Bool + 1]int }
type c struct{ e [int(reflect.Bool) + 1]int }

const K = reflect.UnsafePointer + 1

type d struct{ e [K]int }
type k uint

const X k = 3

type e struct{ e [X]int }
type f struct{ e [X + 1]int }

func main() {
	fmt.Println(len(a{}.e), len(b{}.e), len(c{}.e), len(d{}.e), len(e{}.e), len(f{}.e))
	var z [reflect.UnsafePointer]int
	fmt.Println(len(z))
}
