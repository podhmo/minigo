// Marshal tells a pointer to a nil from a nil pointer, an interface holding
// a typed nil from a nil interface, and names map members through pointers.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type F func()
type G F
type C chan int
type D C

type Z struct{ N int }

func (z *Z) IsZero() bool { return z == nil || z.N == 7 }

type I interface{ IsZero() bool }

type K struct{ A int }

type Up int

func (u Up) MarshalText() ([]byte, error) { return []byte(strings.Repeat("U", int(u))), nil }

type PUp struct{ s string }

func (u *PUp) MarshalText() ([]byte, error) { return []byte("p" + u.s), nil }

type Omit struct {
	P  *[]int `json:",omitzero"`
	A  any    `json:",omitzero"`
	M  any    `json:",omitzero"`
	Q  any    `json:",omitzero"`
	I  I      `json:",omitzero"`
	E  any    `json:",omitzero"`
	PP **int  `json:",omitzero"`
}

type Empty struct {
	P  *[]int `json:",omitempty"`
	A  any    `json:",omitempty"`
	E  any    `json:",omitempty"`
	PP **int  `json:",omitempty"`
	NP *int   `json:",omitempty"`
}

func show(v any) {
	b, err := json.Marshal(v)
	fmt.Println(string(b), err)
	var e *json.UnsupportedTypeError
	if errors.As(err, &e) {
		fmt.Println(e.Type, e.Type.Kind())
	}
}

func keys() {
	n, s, f, b, u := 7, "k", 1.5, true, Up(2)
	pn, pu := &n, &u
	var np *int
	show(map[*int]int{&n: 1})
	show(map[**int]int{&pn: 1})
	show(map[*string]int{&s: 1})
	show(map[*float64]int{&f: 1})
	show(map[any]int{&n: 1})
	show(map[*Up]int{&u: 1})
	show(map[**Up]int{&pu: 1})
	show(map[*PUp]int{{"q"}: 1})
	show(map[any]int{&PUp{"r"}: 1})
	show(map[*PUp]int{nil: 1})
	show(map[*Up]int{nil: 1})
	show(map[*bool]int{&b: 1})
	show(map[*int]int{np: 1})
	show(map[*K]int{{1}: 1})
}

func omits() {
	var xs []int
	var m map[string]int
	var np *int
	var nz *Z
	show(Omit{&xs, xs, m, np, nz, nil, &np})
	show(Omit{})
	show(Empty{&xs, xs, nil, &np, nil})
	show(struct {
		S struct {
			A any
			P *[]int
		} `json:",omitzero"`
		T [1]any `json:",omitzero"`
	}{struct {
		A any
		P *[]int
	}{A: xs}, [1]any{xs}})
	show(struct {
		P *Z         `json:",omitzero"`
		Q *time.Time `json:",omitzero"`
		R any        `json:",omitzero"`
	}{&Z{1}, &time.Time{}, &Z{7}})
}

func funcs() {
	var fn func()
	var g G
	var d D
	show(struct{ F any }{fn})
	show(struct{ F any }{nil})
	show(g)
	show(d)
	show(struct{ X G }{})
	show(struct {
		X G `json:",omitempty"`
	}{})
	show(struct{ X any }{d})
	show([]any{fn})
	show(map[string]any{"a": g})
	show(make(chan int))
	show(make(<-chan string))
	show(func(int) string { return "" })
	show([]chan []Z{nil})
}

func main() {
	keys()
	omits()
	funcs()
}
