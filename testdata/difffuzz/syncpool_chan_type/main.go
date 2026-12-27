package main

import (
	"fmt"
	"sync"
)

var pool = sync.Pool{New: func() any { return make(chan error, 1) }}

func main() {
	c := pool.Get().(chan error)
	pool.Put(c)
	d := pool.Get().(chan error)
	fmt.Printf("%T\n", d)
	var m sync.Map
	m.Store(1, d)
	v, _ := m.Load(1)
	fmt.Printf("%T\n", v)
	_, ok := v.(chan error)
	fmt.Println(ok)
}
