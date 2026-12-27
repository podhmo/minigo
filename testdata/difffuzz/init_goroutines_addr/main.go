// Goroutines started by an initializer take the address of a variable that
// is not initialized yet: all of them get the one &X.
package main

import "fmt"

type getter interface{ Get() *int }

type impl struct{}

func (impl) Get() *int { return &X }

func grab(g getter) (ps [8]*int) {
	start := make(chan struct{})
	done := make(chan struct{})
	for i := range ps {
		go func() {
			<-start
			ps[i] = g.Get()
			done <- struct{}{}
		}()
	}
	close(start)
	for range ps {
		<-done
	}
	return ps
}

var Ps = grab(impl{})
var X = 42

func main() {
	for _, p := range Ps {
		if p != &X || *p != 42 {
			fmt.Println("stray", *p)
		}
	}
	fmt.Println("ok")
}
