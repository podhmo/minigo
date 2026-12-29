package main

import (
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
)

// A pointer to a field of a standard library struct keeps its type when it is
// stored: in a variable, a slice, a parameter, an interface.

type failing complex128

func (*failing) UnmarshalText([]byte) error { return errors.New("always") }

func add(p *int64, n int64) int64 {
	*p += n
	return *p
}

func main() {
	e := &json.SyntaxError{Offset: 3}
	var p *int64
	line := 4
	var l *int
	p, l = &e.Offset, &line
	*p++
	fmt.Println(e.Offset, *p, *l, add(p, 2), add(&e.Offset, 10))
	ps := []*int64{&e.Offset}
	*ps[0] = 40
	fmt.Println(e.Offset)
	fmt.Printf("%T\n", p)
	var x any = &e.Offset
	_, isString := x.(*string)
	q, isInt := x.(*int64)
	fmt.Println(isString, isInt, *q)

	pe := &os.PathError{Op: "open", Path: "b", Err: io.EOF}
	var path *string = &pe.Path
	*path += "/c"
	fmt.Println(pe, *path)

	// reflect: the zero value of a complex kind
	type s struct{ V failing }
	var v s
	f := reflect.ValueOf(&v).Elem().Field(0)
	_, ok := f.Addr().Interface().(encoding.TextUnmarshaler)
	fmt.Println(ok, f.Kind(), f.IsZero())
	v.V = 1i
	fmt.Println(f.IsZero(), reflect.ValueOf(complex64(0)).IsZero())
}
