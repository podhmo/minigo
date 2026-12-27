// reflect.Value.Convert gives the result the target type, so an assertion to
// it succeeds.
package main

import (
	"fmt"
	"reflect"
)

type (
	F  func(int) int
	M  map[string]int
	S  []int
	C  chan int
	T  struct{ A int }
	U  struct{ A int }
	P  *T
	A  [2]int
	I  int
	Q  func(int) int
	Ch <-chan int
)

func main() {
	f := func(i int) int { return i + 1 }
	conv := func(x any, to any) any {
		return reflect.ValueOf(x).Convert(reflect.TypeOf(to)).Interface()
	}
	g, ok := conv(f, F(nil)).(F)
	fmt.Println(ok, g(1))
	q, ok := conv(F(f), Q(nil)).(Q)
	fmt.Println(ok, q(2))
	back, ok := conv(F(f), f).(func(int) int)
	fmt.Println(ok, back(3))
	m, ok := conv(map[string]int{"a": 1}, M(nil)).(M)
	fmt.Println(ok, m)
	s, ok := conv([]int{1}, S(nil)).(S)
	fmt.Println(ok, s)
	c, ok := conv(make(chan int, 3), C(nil)).(C)
	fmt.Println(ok, cap(c))
	u, ok := conv(T{4}, U{}).(U)
	fmt.Println(ok, u)
	a, ok := conv([2]int{5, 6}, A{}).(A)
	fmt.Println(ok, a)
	i, ok := conv(7, I(0)).(I)
	fmt.Println(ok, i)
	for _, x := range []any{conv(f, F(nil)), conv(M{}, map[string]int{}), conv(S{}, []int{}), conv(&T{8}, P(nil)), conv(T{}, U{})} {
		fmt.Printf("%T\n", x)
	}

	ms := M{"a": 1}
	conv(ms, map[string]int{}).(map[string]int)["b"] = 2
	fmt.Println(ms)
	fmt.Println(conv(F(nil), Q(nil)).(Q) == nil)
}
