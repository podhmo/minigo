package main

import (
	"fmt"
	"io"
	"os"
	"reflect"
)

type T struct {
	w io.Writer
	f *os.File
	W io.Writer
}

func main() {
	for _, x := range []any{os.Stdout, os.Stderr, os.Stdin} {
		v := reflect.ValueOf(x)
		fmt.Println(v.Type(), v.Kind(), v.Elem().Type(), v.Elem().NumField(), v.Elem().Field(0).Type(), v.Elem().Field(0).CanInterface())
		t := reflect.ValueOf(&T{os.Stdout, os.Stderr, os.Stdout}).Elem()
		fmt.Println(t.Field(0).Elem().Type(), t.Field(1).Elem().Type(), t.Field(2).Elem().Elem().Type(), t.Field(2).Elem().CanInterface())
	}
}
