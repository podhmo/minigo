// reflect.Value.Bytes returns a []byte, nil for a nil slice, whatever the
// slice or array type of the value is.
package main

import (
	"fmt"
	"reflect"
)

type nb []byte
type na [3]byte
type al = byte

func f(b []byte) int { return len(b) }

func main() {
	src := nb("hey")
	n := reflect.ValueOf(src).Bytes()
	n[0] = 'H'
	fmt.Printf("%T %s %s %T\n", n, n, src, n[0])
	z := reflect.ValueOf(nb(nil)).Bytes()
	fmt.Printf("%T %v %d\n", z, z == nil, len(append(z, 1)))
	z = reflect.ValueOf([]byte(nil)).Bytes()
	fmt.Println(z == nil)
	z = reflect.ValueOf([]byte{}).Bytes()
	fmt.Println(z == nil)
	z = reflect.Zero(reflect.TypeOf([]byte{})).Bytes()
	fmt.Println(z == nil)
	arr := na{1, 2}
	w := reflect.ValueOf(&arr).Elem().Bytes()
	w[2] = 9
	fmt.Printf("%T %d %v\n", w, f(w), arr)
	y := reflect.ValueOf(&arr).Elem().Slice(0, 2).Bytes()
	y[0] = 8
	fmt.Printf("%T %v\n", y, arr)
	a := []al{1}
	fmt.Printf("%T\n", reflect.ValueOf(a).Bytes())
	p := reflect.ValueOf(&a).UnsafePointer()
	p = nil
	fmt.Println(p == nil)
	type S struct{ B nb }
	s := S{nb("x")}
	_, ok := any(reflect.ValueOf(&s).Elem().Field(0).Bytes()).([]byte)
	fmt.Println(ok, reflect.ValueOf(&s).Elem().Field(0).Bytes()[0])
}
