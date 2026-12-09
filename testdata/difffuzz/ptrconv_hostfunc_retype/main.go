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
}
