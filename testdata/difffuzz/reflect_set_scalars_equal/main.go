// A value set through reflect equals one assigned.
package main

import (
	"fmt"
	"reflect"
)

type M string
type T struct {
	S  string
	I  int
	U  uint8
	B  bool
	F  float64
	By []byte
	M  M
	I6 int64
	F3 float32
}

func main() {
	var t T
	v := reflect.ValueOf(&t).Elem()
	v.Field(0).SetString("x")
	v.Field(1).SetInt(3)
	v.Field(2).SetUint(4)
	v.Field(3).SetBool(true)
	v.Field(4).SetFloat(1.5)
	v.Field(5).SetBytes([]byte("a"))
	v.Field(6).SetString("m")
	v.Field(7).SetInt(9)
	v.Field(8).SetFloat(2.5)
	fmt.Println(any(t.S) == any("x"), any(t.I) == any(3), any(t.U) == any(uint8(4)), any(t.B) == any(true), any(t.F) == any(1.5), any(t.M) == any(M("m")), any(t.I6) == any(int64(9)), any(t.F3) == any(float32(2.5)))
	fmt.Println(any("x") == any(t.S), any(3) == any(t.I), any(uint8(4)) == any(t.U), any(true) == any(t.B))
	s := []string{""}
	reflect.ValueOf(s).Index(0).SetString("q")
	fmt.Println(any(s[0]) == any("q"))
	n := reflect.New(reflect.TypeOf("")).Elem()
	n.SetString("z")
	fmt.Println(n.Interface() == any("z"), n.Interface() == "z")
	fmt.Println(reflect.DeepEqual(t.S, "x"), map[any]int{t.S: 1}[any("x")])
}
