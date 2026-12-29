package main

import (
	"fmt"
	"path/filepath"
	"reflect"
	"runtime"
)

// A method that an anonymous struct gets from an embedded field has a wrapper
// made by the compiler, with a name and no source of its own.

type I interface{ M() }

type A struct{}

func (*A) M() {}
func (A) V()  {}

func main() {
	var a struct{ *A }
	var b struct{ A }
	var c struct{ I }
	var d struct {
		*A
		N int `k:"v"`
	}
	for _, x := range []any{a, b, c, d, &a, &b, &c} {
		t := reflect.TypeOf(x)
		for i := range t.NumMethod() {
			pc := t.Method(i).Func.Pointer()
			f := runtime.FuncForPC(pc)
			if f == nil {
				fmt.Println(t, "no func")
				continue
			}
			file, _ := f.FileLine(pc)
			fmt.Println(t, filepath.Base(file), f.Name())
		}
	}
}
