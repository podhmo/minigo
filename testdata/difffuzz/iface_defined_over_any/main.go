// A value in a variable of a type defined as any or error keeps its own
// dynamic type.
package main

import (
	"errors"
	"fmt"
	"reflect"
)

type (
	H any
	G H
	E error
	N int
	S struct {
		V H
		W []H
	}
)

func show(h H)         { fmt.Printf("%T %v %v\n", h, h, reflect.TypeOf(h)) }
func variadic(hs ...H) { fmt.Printf("%T %T\n", hs, hs[0]) }
func ret(x any) H      { return x }

func kind(h H) string {
	switch h.(type) {
	case nil:
		return "nil"
	case int:
		return "int"
	case N:
		return "N"
	case func():
		return "func"
	}
	return "other"
}

func main() {
	show(3)
	show(N(3))
	show("s")
	show([]int{1})
	show(struct{}{})
	show(new(N) != nil)
	variadic(N(1))
	var g G = 'x'
	fmt.Printf("%T %T %T\n", g, H(uint8(1)), ret(2.5))
	s := S{V: N(1), W: []H{1, "a", nil}}
	fmt.Printf("%T %T %T %T\n", s.V, s.W, s.W[1], s.W[2])
	m := map[H]H{1: N(1), N(1): 1}
	fmt.Printf("%d %T %T\n", len(m), m[1], m[N(1)])
	c := make(chan H, 1)
	c <- N(2)
	fmt.Printf("%T\n", <-c)
	var e E = errors.New("x")
	fmt.Printf("%T %v\n", e, e)
	var h H
	fmt.Printf("%T %v %v %s\n", h, h == nil, reflect.TypeOf(h), kind(h))
	h = N(3)
	fmt.Println(h == N(3), h == 3, h == any(N(3)), kind(h), kind(3), kind(func() {}))
	n, ok := h.(N)
	_, isInt := h.(int)
	fmt.Println(n, ok, isInt)
	v := reflect.ValueOf(&s).Elem().Field(0)
	fmt.Println(v.Kind(), v.Type(), v.Elem().Type(), v.Interface())
}
