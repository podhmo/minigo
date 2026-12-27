// A pointer method that assigns to a named slice in an element.
package main

import (
	"fmt"
	"reflect"
)

type RM []byte

func (m *RM) U(d string) { *m = RM(d) }
func (m *RM) W(d string) { *m = append((*m)[:0], d...) }
func set(m *RM)          { *m = RM("z") }

type I interface{ U(string) }

func main() {
	l := []RM{nil, nil, nil}
	q := &l[0]
	q.U("b")
	fmt.Println(l)
	l[1].U("c")
	fmt.Println(l)
	var i I = &l[2]
	i.U("d")
	fmt.Println(l)
	l = append(l, reflect.Zero(reflect.TypeOf(l).Elem()).Interface().(RM))
	l[3].U("e")
	fmt.Println(l)
	x := reflect.ValueOf(&l).Elem()
	x.Set(reflect.Append(x, reflect.Zero(x.Type().Elem())))
	set(&l[4])
	fmt.Println(l)
	l[4] = nil
	l[4].U("f")
	fmt.Println(l)
	x.Set(reflect.Append(x, reflect.Zero(x.Type().Elem())))
	l[5].U("g")
	fmt.Println(l)
	l[5] = RM("h")
	fmt.Println(l)
	var y RM
	reflect.ValueOf(&y).Elem().Set(reflect.Zero(reflect.TypeOf(y)))
	y.U("k")
	fmt.Println(y)
}
