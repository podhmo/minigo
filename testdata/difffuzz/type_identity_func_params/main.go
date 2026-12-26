// A function's dynamic type compares by what its signature names:
// constant array lengths, aliases of the standard library and channel
// elements.
package main

import (
	"fmt"
	"io/fs"
	"os"
	"time"
)

const (
	N     = 2
	M     = N * 2
	T int = 3
)

type D = time.Duration

func arrays([N]int, map[string][M]int, ...[T]string) [N + 1]string { return [3]string{} }

type (
	Both chan int
	Recv <-chan int
)

func both[E any, C ~chan E]() string        { var c C; return fmt.Sprintf("%T", c) }
func recv[E any, C ~<-chan E]() string      { var c C; return fmt.Sprintf("%T", c) }
func infer[E any, C ~chan E](C) (e E)       { return }
func inferRecv[E any, C ~<-chan E](C) (e E) { return }

func main() {
	var f any = arrays
	_, ok := f.(func([2]int, map[string][4]int, ...[3]string) [3]string)
	_, no := f.(func([3]int, map[string][4]int, ...[3]string) [3]string)
	fmt.Println(ok, no)
	_, ok = any(func([2]int) {}).(func([N]int))
	fmt.Println(ok)
	const L = 7
	_, ok = any(func([L]int) [L - T]int { return [4]int{} }).(func([7]int) [4]int)
	fmt.Println(ok)

	var mode any = func(os.FileMode) {}
	_, ok = mode.(func(fs.FileMode))
	fmt.Println(ok)
	_, ok = any(func(D, os.FileInfo, []os.DirEntry) *os.PathError { return nil }).(func(time.Duration, fs.FileInfo, []fs.DirEntry) *fs.PathError)
	fmt.Println(ok)
	switch mode.(type) {
	case func(uint32):
		fmt.Println("uint32")
	case func(fs.FileMode):
		fmt.Println("fs.FileMode")
	}
	fmt.Println(map[any]int{[1]os.FileMode{}: 1}[[1]fs.FileMode{}])
	fmt.Printf("%T %T\n", []os.FileInfo{}, map[string]*os.PathError{})

	fmt.Println(both[<-chan int, chan (<-chan int)]())
	fmt.Println(both[chan<- int, chan chan<- int]())
	fmt.Println(recv[<-chan int, <-chan (<-chan int)]())
	fmt.Println(both[int, Both](), recv[int, Recv]())
	fmt.Println(infer(Both(nil)), infer(make(chan string)) == "", inferRecv(Recv(nil)))
}
