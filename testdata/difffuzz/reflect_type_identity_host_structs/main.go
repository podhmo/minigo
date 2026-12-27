// reflect.New of host types asserts to their pointer types.
package main

import (
	"bytes"
	"fmt"
	"reflect"
	"time"
)

type T struct {
	D time.Time
	P *time.Time
	B *bytes.Buffer
	N time.Duration
	Q *time.Duration
}

func main() {
	ty := reflect.TypeOf(reflect.ValueOf(time.Now).Call(nil)[0].Interface())
	p := reflect.New(ty).Interface().(*time.Time)
	*p = time.Unix(1, 0).UTC()
	d := *p
	fmt.Println(d)
	var t T
	t.D = *p
	t.P = p
	fmt.Println(t.D, t.P.Unix())
	var e time.Time
	e = *t.P
	fmt.Println(e)
	e, f := *p, *t.P
	fmt.Println(e, f)
	g := func(t time.Time) int64 { return t.Unix() }
	fmt.Println(g(*p), g(*t.P))
	s := []time.Time{*p, *t.P}
	fmt.Println(s)
	*p = time.Unix(9, 0).UTC()
	fmt.Println(s, t.P, e)
}
