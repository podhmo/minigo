package main

import (
	"fmt"
	"time"
)

type D time.Duration
type I int64

func main() {
	d := time.Second
	n := uint(3)
	fmt.Println((1<<n)*d, d*(1<<n))
	time.Duration.String(1e3 * time.Millisecond)
	x := D(time.Second)
	fmt.Printf("%T %v %T\n", x*1e1, x*1e1, x/x)
	fmt.Println(time.Duration(5)*1e3, 1e3*time.Duration(5), 2*time.Duration(1.0))
	fmt.Println(d.Seconds()*1e3, int64(d/time.Millisecond), float64(d)/float64(time.Millisecond), d/1.0)
	t := time.Unix(0, 0).UTC().Add(1e3 * time.Hour)
	fmt.Println(t, t.Sub(time.Unix(0, 0))/time.Hour)
	var i any = d / time.Millisecond
	_, ok := i.(time.Duration)
	fmt.Println(ok)
	fmt.Println([]int{1, 2, 3}[d/time.Second])
}
