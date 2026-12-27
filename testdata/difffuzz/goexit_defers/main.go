package main

import (
	"fmt"
	"runtime"
	"sync"
)

func leaf() { defer fmt.Println("leaf defer"); runtime.Goexit(); fmt.Println("never") }
func main() {
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer func() { fmt.Println("recovered", recover()) }()
		leaf()
		fmt.Println("never")
	}()
	wg.Wait()
	var once sync.Once
	done := make(chan bool)
	go func() {
		defer close(done)
		once.Do(func() { defer fmt.Println("once"); runtime.Goexit() })
		fmt.Println("never")
	}()
	<-done
	once.Do(func() { fmt.Println("never") })
	go runtime.Goexit()
	c := make(chan int)
	go func() {
		defer func() { c <- 1 }()
		defer func() { defer func() { fmt.Println(recover()) }(); panic("p") }()
		runtime.Goexit()
	}()
	fmt.Println(<-c)
}
