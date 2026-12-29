package main

import "fmt"

type S struct {
	A int `k:"a"`
}

func (s S) V() {}

type tagged struct {
	A int `k:"b"`
}

func f(t tagged) int { return t.A }

func main() {
	s := &S{1}
	t := (*tagged)(s)
	fmt.Printf("%T\n", *t)
	v := *t
	fmt.Printf("%T\n", v)
	fmt.Println(f(*t))
	*t = tagged{4}
	fmt.Println(s.A, t.A)
	fmt.Printf("%T %T\n", *s, *t)
	var i any = *s
	_, ok := i.(S)
	fmt.Println(ok)
}
