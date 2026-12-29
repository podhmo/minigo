// Calls of host functions and of reflect accessors, each site run more than
// once and with changing operands: the second run takes the resolution the
// first one left, and an operand of another shape must not.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"unicode"
)

type name string
type blob []byte
type point struct{ X, Y int }

func (p point) Len() int { return 100 + p.X }

type lener interface{ Len() int }

func try(f func()) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println("panic:", r)
		}
	}()
	f()
}

func main() {
	var none []byte
	for _, p := range [][2][]byte{{[]byte("ab"), []byte("ab")}, {nil, []byte{}}, {none, []byte("x")}, {blob("q"), []byte("q")}} {
		fmt.Println(bytes.Equal(p[0], p[1]), bytes.HasPrefix(p[1], p[0]), bytes.IndexByte(p[1], 'q'), bytes.Compare(p[0], p[1]))
	}
	for _, s := range []name{"Hello", "", "日本"} {
		fmt.Println(strings.HasPrefix(string(s), "He"), strings.ToUpper(string(s)), strings.IndexByte(string(s), 'l'), strings.IndexRune(string(s), '本'))
	}
	for _, r := range "aB9 本" {
		fmt.Printf("%v %v %c %T\n", unicode.IsLetter(r), unicode.IsUpper(r), unicode.ToLower(r), unicode.ToLower(r))
	}

	for _, v := range []any{[]int{1, 2}, "xyz", [1]string{"a"}, map[string]int{"k": 1}, point{3, 4}, &point{5, 6}, 7, nil} {
		rv := reflect.ValueOf(v)
		fmt.Println(rv.Kind(), rv.IsValid())
		if !rv.IsValid() {
			continue
		}
		fmt.Println(rv.Type(), rv.Type().Kind(), rv.Type().Name(), rv.CanSet(), reflect.TypeOf(v).String())
		if rv.Kind() != reflect.Pointer {
			try(func() { fmt.Println("len", rv.Len()) })
		}
		try(func() { fmt.Println("nil", rv.IsNil()) })
		try(func() { fmt.Println("fields", rv.NumField(), rv.Field(1).Interface()) })
		try(func() { fmt.Println("index", rv.Index(1).Interface()) })
		try(func() { fmt.Println("elem", rv.Elem().Kind(), rv.Type().Elem()) })
	}

	// one site, host and script receivers
	for _, l := range []lener{reflect.ValueOf([]int{1}), point{1, 2}, &bytes.Buffer{}, strings.NewReader("abc")} {
		n := l.Len
		fmt.Printf("%d %d %T\n", l.Len(), n(), n)
	}

	// a variable of another package is read anew each time
	saved := os.Args
	for i := range 3 {
		os.Args = make([]string, i)
		fmt.Println(len(os.Args), errors.ErrUnsupported)
	}
	os.Args = saved

	rv := reflect.ValueOf([]string{"a", "b"})
	defer rv.Len()
	for i := 0; i < rv.Len(); i++ {
		rv.Index(i).SetString(strings.Repeat(rv.Index(i).String(), 2))
	}
	fmt.Println(rv.Interface())
}
