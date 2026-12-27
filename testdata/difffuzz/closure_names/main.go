// runtime.FuncForPC names nested function literals as the compiler does. A
// literal inside one that is passed as an argument is left out: its name
// depends on what the compiler inlines.
package main

import (
	"fmt"
	"runtime"
)

func who() {
	pc, _, _, _ := runtime.Caller(1)
	fmt.Println(runtime.FuncForPC(pc).Name())
}

func run(f func()) { f() }

func big(n int) {
	for i := 0; i < n; i++ {
		fmt.Print("")
	}
}

func main() {
	func() { func() { who() }() }()
	func() {
		big(1)
		big(2)
		big(3)
		defer func() { who() }()
		func() { who() }()
		func() { func() { who() }() }()
	}()
	defer func() { func() { who() }() }()
	done := make(chan bool)
	go func() { func() { who() }(); done <- true }()
	<-done
}
