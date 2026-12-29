package main

import (
	"fmt"
	"reflect"
	"time"
)

type M struct{ N int }

func main() {
	a, b, c := make(chan int, 1), make(chan M, 1), make(chan any, 1)
	recv := func(ch any) reflect.SelectCase {
		return reflect.SelectCase{Dir: reflect.SelectRecv, Chan: reflect.ValueOf(ch)}
	}
	cases := []reflect.SelectCase{recv(a), recv(b), recv(c)}
	show := func(cs []reflect.SelectCase) {
		defer func() {
			if r := recover(); r != nil {
				fmt.Println("panic:", r)
			}
		}()
		i, v, ok := reflect.Select(cs)
		if v.IsValid() {
			fmt.Println(i, v.Type(), v.Interface(), ok)
		} else {
			fmt.Println(i, "invalid", ok)
		}
	}
	b <- M{3}
	show(cases)
	a <- 1
	show(cases)
	c <- "x"
	show(cases)
	def := reflect.SelectCase{Dir: reflect.SelectDefault}
	show(append(cases[:3:3], def))
	show([]reflect.SelectCase{{Dir: reflect.SelectSend, Chan: reflect.ValueOf(b), Send: reflect.ValueOf(M{4})}})
	fmt.Println(<-b)
	go func() { time.Sleep(time.Millisecond); close(b) }()
	show(cases)
	show([]reflect.SelectCase{def, def})
	show([]reflect.SelectCase{{}})
	show([]reflect.SelectCase{{Dir: reflect.SelectSend, Chan: reflect.ValueOf(a)}})
	show([]reflect.SelectCase{{Dir: reflect.SelectSend, Chan: reflect.ValueOf(a), Send: reflect.ValueOf("s")}})
	show([]reflect.SelectCase{{Dir: reflect.SelectRecv, Chan: reflect.ValueOf(3)}})
	show([]reflect.SelectCase{{Dir: reflect.SelectSend, Chan: reflect.ValueOf(b), Send: reflect.ValueOf(M{4})}})
	t := time.NewTimer(time.Millisecond)
	i, _, ok := reflect.Select([]reflect.SelectCase{recv(a), recv(t.C)})
	fmt.Println(i, ok)
	var sc reflect.SelectCase
	fmt.Println(sc.Dir, sc.Chan.IsValid(), reflect.SelectRecv, len(cases))
	fmt.Printf("%T %T\n", sc, sc.Dir)
	sc.Chan = reflect.ValueOf(a)
	sc.Dir = reflect.SelectRecv
	fmt.Println(sc.Chan.Kind(), reflect.TypeOf(sc).NumField(), reflect.TypeOf(sc))
	p := &cases[0]
	p.Chan = reflect.ValueOf((chan int)(nil))
	show([]reflect.SelectCase{*p, def})
}
