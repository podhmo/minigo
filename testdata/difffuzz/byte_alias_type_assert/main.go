package main

import (
	"fmt"
	"strings"
)

type byte = uint8

func main() {
	_, ok := any(strings.IndexByte).(func(string, byte) int)
	fmt.Println(ok)
}
