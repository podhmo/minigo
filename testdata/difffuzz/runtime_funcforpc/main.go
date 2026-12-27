// FuncForPC names functions, methods, method values and literals.
package main

import (
	"fmt"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
)

type T struct{}

func (T) V()  {}
func (*T) P() {}

type G[X any] struct{}

func (G[X]) M()      {}
func top()           {}
func gen[X any](x X) {}

var pkgv = func() {}

func name(f any) {
	p := reflect.ValueOf(f).Pointer()
	fn := runtime.FuncForPC(p)
	file, line := fn.FileLine(p)
	fmt.Println(fn.Name(), filepath.Base(file), line, fn.Entry() == p)
}
func outer() func() { return func() {} }
func caller() {
	pc, _, line, ok := runtime.Caller(0)
	f := runtime.FuncForPC(pc)
	_, l := f.FileLine(pc)
	fmt.Println(f.Name(), ok, l == line)
	pcs := make([]uintptr, 5)
	n := runtime.Callers(1, pcs)
	fmt.Println(n > 1)
	fr, _ := runtime.CallersFrames(pcs[:n]).Next()
	fmt.Println(fr.Function, fr.Func.Name())
}
func (t *T) call() {
	func() {
		pc, _, _, _ := runtime.Caller(0)
		fmt.Println(runtime.FuncForPC(pc).Name())
		pc, _, _, _ = runtime.Caller(1)
		fmt.Println(runtime.FuncForPC(pc).Name())
	}()
}
func main() {
	name(top)
	name(func() {})
	name(outer())
	name(strings.ToUpper)
	name(T.V)
	name((*T).P)
	name(T{}.V)
	name((&T{}).P)
	for i := range 2 {
		name(func() { _ = i })
	}
	m, _ := reflect.TypeOf(&T{}).MethodByName("P")
	fmt.Println(runtime.FuncForPC(m.Func.Pointer()).Name())
	caller()
	(&T{}).call()
	fmt.Println(runtime.FuncForPC(0) == nil)
	name(gen[int])
	name(G[int]{}.M)
	func() { func() { caller2() }() }()
}
func caller2() { pc, _, _, _ := runtime.Caller(1); fmt.Println(runtime.FuncForPC(pc).Name()) }
