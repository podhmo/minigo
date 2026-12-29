package main

import (
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"runtime/debug"
	"time"
)

type s struct{ i int }
type sPtr *s

func same(a, b any) bool { return a == b }

func main() {
	fmt.Println(reflect.DeepEqual(time.Now, time.Now), reflect.DeepEqual(any(main), any(main)))
	fmt.Println(reflect.DeepEqual([]func(){nil}, []func(){nil}), reflect.DeepEqual([]func(){main}, []func(){main}))
	p := &s{1}
	var q sPtr = p
	fmt.Printf("%T %T %v %v\n", q, p, same(q, p), reflect.TypeOf(q) == reflect.TypeOf(p))
	fmt.Printf("%#v %#v %v %+v\n", q, p, q, q)
	e := fmt.Errorf("a %w", errors.New("x"))
	fmt.Printf("%T %T\n", e, fmt.Errorf("a %w %w", e, e))
	fmt.Println(reflect.TypeOf(e), reflect.TypeOf(e).Elem().Field(0).Name)
	fmt.Println(debug.SetGCPercent(50), debug.SetGCPercent(100), debug.SetMemoryLimit(-1))
	debug.FreeOSMemory()
	func() {
		defer func() { fmt.Println("recovered", recover()) }()
		reflect.ValueOf(func() { panic("p") }).Call(nil)
	}()
	done := make(chan bool)
	go func() {
		defer close(done)
		defer func() { fmt.Println("goexit", recover()) }()
		reflect.ValueOf(exit).Call(nil)
		fmt.Println("unreached")
	}()
	<-done
}
func exit() { runtime.Goexit() }
