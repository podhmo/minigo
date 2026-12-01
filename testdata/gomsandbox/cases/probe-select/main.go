package main

import (
	"fmt"
	"time"
)

func main() {
	ch := make(chan int, 1)
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	count := 0
	for count < 2 {
		select {
		case <-tick.C:
			ch <- count + 1
		case v := <-ch:
			count = v
		}
	}
	fmt.Println(count)
}
