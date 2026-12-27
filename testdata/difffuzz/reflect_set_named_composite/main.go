// A composite stored through reflect takes the declared type of the variable.
package main

import (
	"fmt"
	"reflect"
)

type L []string
type A [2]string
type M map[string]int
type F func() int
type P *int
type S struct {
	L
	A A
	M M
	F F
	P P
	I any
	X struct{ N int }
}
type N struct{ N int }

func main() {
	var s S
	v := reflect.ValueOf(&s).Elem()
	n := 3
	for i, x := range []any{[]string{"a"}, [2]string{"b"}, map[string]int{"c": 1}, func() int { return 4 }, &n, []string{"z"}, N{5}} {
		v.Field(i).Set(reflect.ValueOf(x))
		fmt.Println(v.Field(i).Type(), v.Field(i).Kind())
	}
	fmt.Printf("%T %T %T %T %T %T %T\n", s.L, s.A, s.M, s.F, s.P, s.I, s.X)
	fmt.Println(reflect.DeepEqual(s.L, L{"a"}), reflect.DeepEqual(s.A, A{"b"}), reflect.DeepEqual(s.M, M{"c": 1}), any(s.A) == any(A{"b"}), any(s.P) == any(P(&n)))
	_, ok := any(s.L).(L)
	fmt.Println(ok)
	m := map[string]L{}
	reflect.ValueOf(m).SetMapIndex(reflect.ValueOf("k"), reflect.ValueOf([]string{"q"}))
	fmt.Printf("%T\n", any(m["k"]))
	l := reflect.Append(reflect.ValueOf([]L{}), reflect.ValueOf([]string{"q"})).Interface().([]L)
	fmt.Printf("%T %v\n", any(l[0]), reflect.DeepEqual(l, []L{{"q"}}))
	a := []string{"s"}
	v.Field(0).Set(reflect.ValueOf(a))
	a[0] = "shared"
	fmt.Println(s.L)
}
