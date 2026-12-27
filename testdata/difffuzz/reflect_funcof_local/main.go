// FuncOf over types of one name that two functions declare.
package main

import (
	"fmt"
	"reflect"
)

func f() reflect.Type  { type T struct{ N int }; return reflect.TypeOf(T{}) }
func g() reflect.Type  { type T struct{ S string }; return reflect.TypeOf(T{}) }
func fl() reflect.Type { type T struct{ N int }; return reflect.TypeOf(func(T) {}) }
func gl() reflect.Type { type T struct{ S string }; return reflect.TypeOf(func(T) {}) }
func fs() (reflect.Type, reflect.Type) {
	type T struct{ N int }
	t := reflect.TypeOf(T{})
	return reflect.FuncOf([]reflect.Type{t}, nil, false), reflect.TypeOf(func(T) {})
}
func main() {
	a, b := f(), g()
	fa, fb := reflect.FuncOf([]reflect.Type{a}, nil, false), reflect.FuncOf([]reflect.Type{b}, nil, false)
	fmt.Println(fa == fb, fa.In(0) == a, fb.In(0) == b, fb.In(0).Field(0).Name)
	ra := reflect.FuncOf(nil, []reflect.Type{reflect.SliceOf(b), a}, false)
	fmt.Println(ra.Out(0).Elem() == b, ra.Out(1) == a)
	x, y := fl(), gl()
	fmt.Println(x == y, x.In(0).Field(0).Name, y.In(0).Field(0).Name)
	p, q := fs()
	fmt.Println(p == q, p)
	fmt.Println(reflect.SliceOf(a) == reflect.SliceOf(b), reflect.PointerTo(b).Elem() == b, reflect.MapOf(reflect.TypeOf(""), a) == reflect.MapOf(reflect.TypeOf(""), b))
}
func init() {
	a, b := f(), g()
	v := reflect.FuncOf([]reflect.Type{reflect.TypeOf(1), reflect.SliceOf(a)}, []reflect.Type{b}, true)
	w := reflect.FuncOf([]reflect.Type{reflect.TypeOf(1), reflect.SliceOf(b)}, []reflect.Type{b}, true)
	fmt.Println(v == w, v, v.IsVariadic(), w.In(1).Elem() == b)
	type L struct{}
	fmt.Println(reflect.FuncOf([]reflect.Type{reflect.TypeOf(""), reflect.TypeOf([]L{})}, []reflect.Type{reflect.TypeFor[error]()}, true) == reflect.TypeOf(func(string, ...L) error { return nil }))
}
