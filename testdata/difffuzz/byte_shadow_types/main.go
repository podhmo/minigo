package main

import (
	"fmt"
	"reflect"
)

type byte struct{}

func main() {
	a := make([]byte, 4)
	b := make([]uint8, 4)
	fmt.Println(reflect.TypeOf(a).String(), reflect.TypeOf(b).String(), reflect.TypeOf(a) == reflect.TypeOf(b), reflect.DeepEqual(a, b))
}
