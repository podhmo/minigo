package main

import (
	"fmt"
	"reflect"
)

const Big = 1 << 3

type P [2]int

func main() {
	fmt.Println(reflect.TypeOf([other]uint8{}).Len())
	t := reflect.TypeOf(S{})
	for i := 0; i < t.NumField(); i++ {
		fmt.Println(t.Field(i).Type.Len(), t.Field(i).Type)
	}
}

type S struct {
	a [other * 2]byte
	b [Big]P
	c [len("abc")]int
}

const other = Big + 1
