package main

import (
	"fmt"
	"runtime"
)

func where(skip int) int { _, _, l, _ := runtime.Caller(skip); return l }

func a(p bool) (s int) {
	defer func() {
		defer func() { recover() }()
		defer func() { s = where(3) }()
		recover()
	}()
	defer func() { s = where(2) }()
	if p {
		panic(1)
	}
	return 0
}

func e() (s int) {
	x := 0
	defer func() { s = where(2) }()
	defer func() {
		x++
	}()
	return x +
		1
}

func main() {
	fmt.Println(a(true), a(false), e())
}
