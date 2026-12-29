package main

import (
	"errors"
	"fmt"
	"math"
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

func init() {
	f, nan := func() {}, math.NaN()
	fs, ns := []func(){f}, []float64{nan, nan}
	g := f
	fmt.Println(reflect.DeepEqual(&f, &f), reflect.DeepEqual(&f, &g), reflect.DeepEqual(&nan, &nan), reflect.DeepEqual(nan, nan))
	fmt.Println(reflect.DeepEqual(fs, fs[:1]), reflect.DeepEqual(ns, ns[:2]), reflect.DeepEqual(ns[:1], ns[1:]))
	fmt.Println(reflect.DeepEqual([1]func(){f}, [1]func(){f}), reflect.DeepEqual([1]float64{nan}, [1]float64{nan}))
	arr := [1]func(){f}
	fmt.Println(reflect.DeepEqual(arr, arr), reflect.DeepEqual(&arr, &arr))
	m := map[int]func(){1: f}
	fmt.Println(reflect.DeepEqual(m, m), reflect.DeepEqual(m, map[int]func(){1: f}))
}
