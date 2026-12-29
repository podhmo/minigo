package main

import (
	"fmt"
	"reflect"
	"sync"
	"time"
)

type A struct{ time.Time }
type B struct {
	A
	sync.Mutex
}
type C struct {
	A
	*B
	loc2 int
}
type D struct {
	time.Time
	A
}
type E struct {
	D
	X struct{ wall int }
}
type G time.Time
type H struct{ G }
type I struct {
	H
	F
}
type F struct{ wall int }

func main() {
	for _, v := range []any{A{}, B{}, C{}, D{}, E{}, H{}, I{}, &struct{ B }{}} {
		t := reflect.TypeOf(v)
		if t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		for _, n := range []string{"wall", "loc", "Time", "Mutex", "A", "loc2", "ext", "zz"} {
			f, ok := t.FieldByName(n)
			fmt.Println(t, n, f.Name, f.Index, ok, f.Type, f.PkgPath)
		}
	}
}
