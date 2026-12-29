package main

import (
	"bytes"
	"fmt"
	"io"
	"reflect"
	"strings"
	"sync"
	"time"
)

type A struct{ time.Time }
type B struct{ *bytes.Buffer }
type C struct{ sync.Mutex }
type D struct {
	A
	X int
}
type E struct {
	*strings.Reader
	N int
}

func (E) Len() string { return "" }

type F struct {
	*bytes.Buffer
	*strings.Reader
}
type G D
type W interface{ Write([]byte) (int, error) }
type W2 interface{ Write([]byte) error }

func main() {
	ifs := []reflect.Type{reflect.TypeFor[fmt.Stringer](), reflect.TypeFor[io.Writer](), reflect.TypeFor[io.Reader](), reflect.TypeFor[sync.Locker](), reflect.TypeFor[W](), reflect.TypeFor[W2](), reflect.TypeFor[interface{ Len() string }](), reflect.TypeFor[interface{ Unix() int64 }]()}
	for _, x := range []any{A{}, &A{}, B{}, &B{}, &C{}, D{}, &D{}, E{}, F{}, G{}} {
		t := reflect.TypeOf(x)
		fmt.Print(t, " ", t.NumMethod(), reflect.ValueOf(x).NumMethod())
		for _, i := range ifs {
			fmt.Print(" ", t.Implements(i), t.AssignableTo(i))
		}
		fmt.Println()
		for i := range min(t.NumMethod(), 4) {
			m := t.Method(i)
			fmt.Println(m.Name, m.Type, m.Index)
		}
		if m, ok := t.MethodByName("String"); ok {
			fmt.Println(m.Name, m.Type, m.Index)
		}
	}
	v := reflect.ValueOf(A{time.Unix(0, 0).UTC()})
	fmt.Println(v.MethodByName("Unix").Call(nil)[0], v.MethodByName("Unix").Type())
	m, _ := v.Type().MethodByName("Year")
	fmt.Println(m.Func.Call([]reflect.Value{v})[0], m.Func.Type())
	w := reflect.New(reflect.TypeFor[fmt.Stringer]()).Elem()
	w.Set(v)
	fmt.Println(w.Interface())
}
