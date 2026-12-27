// reflect.DeepEqual of maps converted to a named type.
package main

import (
	"fmt"
	"reflect"
)

type M map[string]int
type L []string

func main() {
	m := map[string]int{"c": 1}
	fmt.Println(reflect.DeepEqual(M(m), M{"c": 1}), reflect.DeepEqual(any(M(m)), any(M{"c": 1})), reflect.DeepEqual(M(m), m), reflect.DeepEqual(M{}, M(map[string]int{})), reflect.DeepEqual(L([]string{"a"}), L{"a"}), reflect.DeepEqual(M(nil), M{}))
	x := struct{ A any }{M(m)}
	y := struct{ A any }{M{"c": 1}}
	fmt.Println(reflect.DeepEqual(x, y))
}

type I interface{}
type R map[string]any

func init() {
	var e any = map[string]int{"c": 1}
	fmt.Println(reflect.DeepEqual(I(map[string]int{"c": 1}), e))
	a := R{}
	a["x"] = a
	b := R{}
	b["x"] = b
	fmt.Println(reflect.DeepEqual(a, b), reflect.DeepEqual(R(map[string]any{"q": 1}), R{"q": 1}), reflect.DeepEqual(map[string]M{"a": M(map[string]int{})}, map[string]M{"a": {}}))
	p, q := M(map[string]int{"c": 1}), M{"c": 1}
	fmt.Println(reflect.DeepEqual(&p, &q))
}
