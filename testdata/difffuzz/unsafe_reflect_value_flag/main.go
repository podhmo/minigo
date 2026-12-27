// go-spew's change of the flag field of a reflect.Value.
package main

import (
	"fmt"
	"reflect"
	"unsafe"
)

type flag uintptr

var off = func() uintptr { f, _ := reflect.TypeOf(reflect.Value{}).FieldByName("flag"); return f.Offset }()

func ff(v *reflect.Value) *flag { return (*flag)(unsafe.Pointer(uintptr(unsafe.Pointer(v)) + off)) }

type t0 int

func (t t0) String() string { return fmt.Sprintf("t0<%d>", int(t)) }

type P struct{ n int }

func (p *P) String() string { return fmt.Sprintf("P<%d>", p.n) }

type T struct {
	A t0
	t0
	a  t0
	p  P
	s  string
	m  map[string]int
	pp *P
	e  error
}

func un(v reflect.Value) reflect.Value { f := ff(&v); *f &^= 1<<5 | 1<<6; *f |= 1 << 8; return v }
func main() {
	f, ok := reflect.TypeOf(reflect.Value{}).FieldByName("flag")
	fmt.Println(f.Name, f.Type, f.Type.Kind(), f.Offset, ok)
	t := T{A: 1, t0: 2, a: 3, p: P{4}, s: "x", m: map[string]int{"a": 1}, pp: &P{5}}
	for i := 0; i < 8; i++ {
		v := reflect.ValueOf(t).Field(i)
		w := reflect.ValueOf(&t).Elem().Field(i)
		fmt.Printf("%d %#x %#x\n", i, *ff(&v)&^(1<<7), *ff(&w)&^(1<<7))
	}
	v := reflect.ValueOf(t).Field(2)
	fmt.Println(v.CanInterface(), v.CanAddr())
	u := un(v)
	fmt.Println(v.CanInterface(), v.CanAddr(), u.CanInterface(), u.CanAddr(), u.Interface(), u.Addr().Interface().(fmt.Stringer).String())
	u = un(reflect.ValueOf(t).Field(3))
	fmt.Println(u.Addr().Interface())
	u = un(reflect.ValueOf(&t).Elem().Field(4))
	u.SetString("changed")
	fmt.Println(t.s)
	u = un(reflect.ValueOf(P{9}))
	fmt.Println(u.Addr().Interface())
	var z reflect.Value
	fmt.Println(*ff(&z))
}
