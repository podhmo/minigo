package main

import (
	"context"
	"fmt"
)

type P *context.CancelFunc

func main() {
	var cancel context.CancelFunc
	var p P = &cancel
	_, c := context.WithCancel(context.Background())
	*p = c
	cancel()
	fmt.Println("ok")

	_, c2 := context.WithCancel(context.Background())
	f := (func())(c2)
	var a any = f
	_, ok := a.(func())
	fmt.Println(ok)
}
