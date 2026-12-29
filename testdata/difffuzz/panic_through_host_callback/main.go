package main

import (
	"errors"
	"fmt"
	"iter"
	"reflect"
)

var ex = errors.New("ex")

func main() {
	try := func(name string, f func()) {
		defer func() { r := recover(); fmt.Println(name, r, r == any(ex)) }()
		f()
	}
	s := func(yield func(int) bool) { yield(1); panic(ex) }
	try("pull", func() { n, stop := iter.Pull(iter.Seq[int](s)); defer stop(); fmt.Println(n()); fmt.Println(n()) })
	try("seq", func() {
		for v := range reflect.ValueOf(s).Seq() {
			fmt.Println(v)
		}
	})
	try("body", func() {
		for range reflect.ValueOf(s).Seq() {
			panic(ex)
		}
	})
	try("pullseq", func() {
		n, stop := iter.Pull(reflect.ValueOf(s).Seq())
		defer stop()
		fmt.Println(n())
		fmt.Println(n())
	})
}
