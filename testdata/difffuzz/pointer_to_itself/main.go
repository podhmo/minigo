package main

import (
	"fmt"
	"reflect"
)

// type P *P: a P and a *P are assignable to each other.

type P *P

func main() {
	packageLevel()

	type P *P
	var q P
	p := &q
	q = p
	fmt.Println(q != nil, *q == q)
	reflect.ValueOf(&q).Elem().Set(reflect.New(reflect.TypeOf(q).Elem()))
	fmt.Println(*q == nil)
	tp, tq := reflect.TypeOf(p), reflect.TypeOf(q)
	fmt.Println(tp.AssignableTo(tq), tq.AssignableTo(tp), tp.ConvertibleTo(tq), tp.Elem() == tq)
}

func packageLevel() {
	var q P
	p := &q
	q = p
	fmt.Println(q != nil, *q == q)
	reflect.ValueOf(&q).Elem().Set(reflect.New(reflect.TypeOf(q).Elem()))
	fmt.Println(*q == nil)
	tp, tq := reflect.TypeOf(p), reflect.TypeOf(q)
	fmt.Println(tp.AssignableTo(tq), tq.AssignableTo(tp), tp.ConvertibleTo(tq), tp.Elem() == tq)
}
