package main

import (
	"fmt"
	"reflect"
)

type S struct {
	A int `k:"a"`
}

func (s *S) M() {}
func (s S) V()  {}

type L []int

func (l L) V() {}

type I interface{ M() }
type VI interface{ V() }

type tagged struct {
	A int `k:"b"`
}

func main() {
	type plain S
	type pl L
	s := &S{1}
	for _, x := range []any{(*plain)(s), plain(*s), pl(L{1}), (*pl)(&L{1}), (*tagged)(s)} {
		v := reflect.ValueOf(x)
		_, m := x.(I)
		_, vv := x.(VI)
		fmt.Println(v.Type(), v.NumMethod(), m, vv)
		if v.Kind() == reflect.Pointer {
			e := v.Elem()
			fmt.Println(" elem", e.Type(), e.NumMethod(), e.Addr().Type(), e.Addr().NumMethod())
			_, m = e.Interface().(VI)
			_, vv = e.Addr().Interface().(I)
			fmt.Println(" ", m, vv, v.Type().Elem() == e.Type())
			if e.Kind() == reflect.Struct {
				fmt.Println(" ", e.Type().Field(0).Tag)
				e.Field(0).SetInt(5)
			}
		}
	}
	fmt.Println(s.A)
	var i any = *(*plain)(s)
	_, ok := i.(VI)
	fmt.Printf("%T %v\n", i, ok)
	p := (*plain)(s)
	p.A = 9
	i = *p
	_, ok = i.(VI)
	fmt.Printf("%T %v %d\n", i, ok, s.A)
	q := *p
	i = &q
	_, ok = i.(VI)
	fmt.Printf("%T %v\n", i, ok)
	r := (*tagged)(p)
	fmt.Println(reflect.TypeOf(*r).Field(0).Tag)
}
