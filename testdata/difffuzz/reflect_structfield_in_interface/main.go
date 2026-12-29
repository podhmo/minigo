package main

import (
	"fmt"
	"reflect"
)

type S struct{ A, B int }

func main() {
	f := reflect.TypeOf(S{}).Field(1)
	var x any = f
	g := x.(reflect.StructField)
	fmt.Println(g.Name)
	l := []any{f, reflect.ValueOf(3), reflect.TypeOf(1)}
	h, ok := l[0].(reflect.StructField)
	fmt.Println(h.Name, ok)
	_, ok = l[0].(*reflect.StructField)
	fmt.Println(ok)
	switch v := l[0].(type) {
	case reflect.StructField:
		fmt.Println("sf", v.Index)
	}
	m, _ := reflect.TypeOf(x).MethodByName("IsExported")
	fmt.Println(m.Name)
	p := &f
	x = p
	q, ok := x.(*reflect.StructField)
	fmt.Println(q.Name, ok)
	_, ok = x.(reflect.StructField)
	fmt.Println(ok)
}
