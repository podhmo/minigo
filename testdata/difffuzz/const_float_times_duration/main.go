package main

import (
	"fmt"
	"time"
)

const forever = 1e6 * time.Second
const half = 1.5 * float64(time.Second)

func main() {
	fmt.Println(forever)
	const k = 2e3 * time.Millisecond
	time.Sleep(k / 1000)
	d := 1e3 * time.Millisecond
	fmt.Printf("%T %v %T\n", d, d, half)
}
