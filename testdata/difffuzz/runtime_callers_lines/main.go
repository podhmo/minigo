// runtime.CallersFrames reports the line of each call in chains, deferred
// functions, package variables and goroutines.
package main

import (
	"fmt"
	"runtime"
	"strings"
)

type T struct{}

func (t T) A() T { show(); return t }
func (t T) B(x int) T {
	show()
	return t
}

func show() int {
	var pcs [12]uintptr
	n := runtime.Callers(2, pcs[:])
	fr := runtime.CallersFrames(pcs[:n])
	for {
		f, more := fr.Next()
		if !strings.HasPrefix(f.Function, "runtime.") {
			fmt.Println(f.Function, f.Line)
		}
		if !more {
			break
		}
	}
	fmt.Println("--")
	return 1
}

var g = func() int { return func() int { return show() }() }()

func init() { show() }
func init() { func() { show() }() }

func main() {
	T{}.
		A().
		B(1).
		B(
			show(),
		)
	func() {
		func() {
			show()
		}()
		defer func() {
			show()
		}()
	}()
	fmt.Println(
		show(),
		func() int {
			return show()
		}(),
	)
	x := []func() int{
		func() int { return show() },
	}
	x[0]()
	done := make(chan int)
	go func() {
		show()
		close(done)
	}()
	<-done
	_ = 1 +
		show() +
		show()
}
