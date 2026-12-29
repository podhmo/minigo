package main

import "fmt"

type S []int
type M map[string]int

func main() {
	a := append([][]int{}, S{1})
	b := append([]map[string]int{}, M{"a": 1})
	var n S
	a = append(a, n)
	var nm M
	b = append(b, nm)
	fmt.Printf("%T %T %T %T %v %v\n", a[0], b[0], a[1], b[1], a[1] == nil, b[1] == nil)
	c := []map[string]int{M{"x": 1}, nm}
	fmt.Printf("%T %T %v\n", c[0], c[1], c[1] == nil)
	var i any = append([]any{}, M{}, S{})
	fmt.Printf("%T %T\n", i.([]any)[0], i.([]any)[1])
	c[0]["y"] = 3
	k := M{"q": 1}
	var l map[string]int = k
	l["r"] = 2
	fmt.Println(len(k), len(l))
	k = l
	fmt.Printf("%T\n", k)
}
