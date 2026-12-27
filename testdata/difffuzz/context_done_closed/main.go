package main

import (
	"context"
	"fmt"
	"time"
)

func main() {
	ctx, can := context.WithCancel(context.Background())
	can()
	x, ok := <-ctx.Done()
	fmt.Printf("%T %v %v\n", x, x, ok)
	y := <-ctx.Done()
	fmt.Println(y, y == struct{}{})
	select {
	case z := <-ctx.Done():
		fmt.Println(z)
	case <-time.After(time.Second):
	}
	var a any = <-ctx.Done()
	fmt.Println(a == nil)
	for v := range ctx.Done() {
		fmt.Println(v)
	}
}
