// Inference from a generic struct whose argument is a host struct.
package main

import (
	"fmt"
	"time"
)

type FB[T, C any] struct {
	Val T
	Cfg C
}
type TC struct{ L []string }

func one[T, C any](b FB[T, C])               { fmt.Printf("%T\n", b) }
func two[T, C any](b FB[T, C], a T)          { fmt.Printf("%T\n", b) }
func three[T, C any](b FB[T, C], f func() T) { fmt.Printf("%T\n", b) }
func try(f func()) {
	defer func() {
		if e := recover(); e != nil {
			fmt.Println("ERR", e)
		}
	}()
	f()
}

func main() {
	one(FB[time.Time, TC]{})
	v := FB[time.Time, TC]{}
	one(v)
	try(func() { two(FB[time.Time, TC]{}, time.Time{}) })
	try(func() { three(FB[time.Time, TC]{}, func() time.Time { return time.Time{} }) })
	try(func() { two(v, time.Now()) })
}
