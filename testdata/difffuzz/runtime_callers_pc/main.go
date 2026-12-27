// A PC from runtime.Callers resolves to a function and line later on.
package main

import (
	"fmt"
	"runtime"
)

type T struct{}

func (T) val() (string, int)  { return where(0) }
func (*T) ptr() (string, int) { return where(0) }

func where(skip int) (string, int) {
	var pcs [32]uintptr
	n := runtime.Callers(skip+2, pcs[:])
	pc := pcs[:n][0] - 1
	fn := runtime.FuncForPC(pc)
	_, line := fn.FileLine(pc)
	return fn.Name(), line
}

func caller() uintptr {
	var pcs [3]uintptr
	n := runtime.Callers(2, pcs[:])
	f, _ := runtime.CallersFrames(pcs[:n]).Next()
	return f.PC
}

var initpc = caller()

func main() {
	fmt.Println(where(0))
	fmt.Println(T{}.val())
	fmt.Println((&T{}).ptr())
	func() { fmt.Println(where(0)) }()
	f := runtime.FuncForPC(initpc)
	fmt.Println(f.Name())
	_, l := f.FileLine(initpc)
	fmt.Println(l, f.Entry() != 0)
	pc, _, line, ok := runtime.Caller(0)
	fmt.Println(runtime.FuncForPC(pc).Name(), line, ok)
}
