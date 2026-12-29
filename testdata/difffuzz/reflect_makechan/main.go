package main

import (
	"fmt"
	"reflect"
	"time"
)

type P struct{ A int }
type C chan P

func try(n string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println(n, "panic", r)
		}
	}()
	f()
}
func main() {
	for _, t := range []reflect.Type{reflect.TypeFor[chan int](), reflect.TypeFor[chan P](), reflect.TypeFor[C](), reflect.ChanOf(reflect.BothDir, reflect.TypeOf(P{})), reflect.ChanOf(reflect.BothDir, reflect.TypeOf("")), reflect.TypeFor[chan *P](), reflect.TypeFor[chan error](), reflect.TypeFor[chan time.Time](), reflect.TypeFor[chan any]()} {
		c := reflect.MakeChan(t, 2)
		fmt.Printf("%v %v %T %v %v %v\n", c.Type(), c.Kind(), c.Interface(), c.Len(), c.Cap(), c.IsNil())
		c.Send(reflect.Zero(t.Elem()))
		fmt.Println(c.TrySend(reflect.Zero(t.Elem())), c.TrySend(reflect.Zero(t.Elem())), c.Len())
		v, ok := c.Recv()
		fmt.Println(v.IsValid(), ok, v.Type())
		c.Close()
		v, ok = c.Recv()
		fmt.Println(ok)
		v, ok = c.Recv()
		fmt.Println(ok, v.IsValid(), v.Kind(), v)
		v, ok = c.TryRecv()
		fmt.Println(ok, v.IsValid())
		try("send", func() { c.Send(reflect.Zero(t.Elem())) })
		try("close", func() { c.Close() })
	}
	c := reflect.MakeChan(reflect.TypeFor[chan int](), 0)
	go func() {
		defer c.Close()
		for i := range 3 {
			c.Send(reflect.ValueOf(i))
		}
	}()
	for x := range c.Interface().(chan int) {
		fmt.Println(x)
	}
	d := reflect.MakeChan(reflect.ChanOf(reflect.BothDir, reflect.TypeOf(P{})), 0)
	go func() { ch := d.Interface().(chan P); ch <- P{4}; close(ch) }()
	for {
		v, ok := d.Recv()
		if !ok {
			break
		}
		fmt.Println(v.Interface().(P).A, v.Field(0))
	}
	v, ok := reflect.MakeChan(reflect.TypeFor[chan int](), 0).TryRecv()
	fmt.Println(v.IsValid(), ok)
	try("n", func() { reflect.MakeChan(reflect.TypeFor[<-chan int](), 0) })
	try("n", func() { reflect.MakeChan(reflect.TypeFor[int](), 0) })
	try("n", func() { reflect.MakeChan(reflect.TypeFor[chan int](), -1) })
	fmt.Println(reflect.ValueOf(complex64(0)).Kind())
}
