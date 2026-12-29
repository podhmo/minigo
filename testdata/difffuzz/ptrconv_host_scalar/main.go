package main

import (
	"flag"
	"fmt"
	"io/fs"
	"reflect"
	"sync/atomic"
	"time"
)

type D int64
type cfg struct {
	T    time.Duration
	Mode fs.FileMode
	M    time.Month
}

func main() {
	d := 3 * time.Second
	atomic.AddInt64((*int64)(&d), 5)
	fmt.Println(d)
	var e time.Duration = 4
	atomic.StoreInt64((*int64)(&e), 9)
	fmt.Println(e, e.String(), atomic.LoadInt64((*int64)(&e)))
	c := cfg{1, 0o644, time.March}
	p, q, r := (*int64)(&c.T), (*uint32)(&c.Mode), (*int)(&c.M)
	fmt.Printf("%T %v %T %v %T %v\n", *p, *p, *q, *q, *r, *r)
	*p, *q, *r = 2, 0o755, 4
	fmt.Println(c.T, c.Mode, c.M)
	*p++
	*r += 2
	fmt.Println(c.T, c.M)
	var x any = *p
	_, ok := x.(int64)
	fmt.Println(ok, reflect.TypeOf(p), reflect.TypeOf(*p))
	var n int64 = 1500
	td := (*time.Duration)(&n)
	fmt.Println(*td, td.String())
	*td = time.Second
	fmt.Printf("%T %v\n", n, n)
	u := D(3)
	*(*time.Duration)(&u) = 8
	fmt.Printf("%T %v %v\n", u, u, *(*time.Duration)(&u))
	f := flag.NewFlagSet("x", flag.ContinueOnError)
	f.Int64Var((*int64)(&d), "d", 77, "")
	fmt.Println(d, f.Parse([]string{"-d", "88"}), d)
	ds := []time.Duration{1, 2}
	*(*int64)(&ds[1]) = 6
	fmt.Println(ds, *(*int64)(&ds[1])+1)
	w := time.Monday
	pw := (*int)(&w)
	*pw = 2
	fmt.Println(w, *pw)
}

type G struct {
	n D
	d time.Duration
	s S
}
type S string

func init() {
	g := &G{1, 2, "x"}
	fmt.Println(atomic.AddInt64((*int64)(&g.n), 4), atomic.SwapInt64((*int64)(&g.d), 7))
	fmt.Printf("%T %v %T %v\n", g.n, g.n, g.d, g.d)
	fmt.Printf("%T\n", atomic.LoadInt64((*int64)(&g.n)))
	fmt.Println(atomic.CompareAndSwapInt64((*int64)(&g.d), 7, 8), g.d)
	f := flag.NewFlagSet("x", flag.ContinueOnError)
	f.Int64Var((*int64)(&g.n), "n", 77, "")
	f.StringVar((*string)(&g.s), "s", "def", "")
	f.Int64Var((*int64)(&g.d), "d", 5, "")
	fmt.Printf("%T %v %T %v %T %v\n", g.n, g.n, g.d, g.d, g.s, g.s)
	fmt.Println(f.Parse([]string{"-d", "88", "-s", "yy", "-n", "3"}))
	fmt.Printf("%T %v %T %v %T %v\n", g.n, g.n, g.d, g.d, g.s, g.s)
	var u32 uint32 = 4
	fmt.Printf("%T %v\n", atomic.LoadUint32(&u32), atomic.AddUint32(&u32, ^uint32(0)))
}
