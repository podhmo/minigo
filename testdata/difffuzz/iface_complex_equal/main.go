// Complex values in interfaces, computed and constant.
package main

import "fmt"

func main() {
	a := complex128(1 + 2i)
	b := complex(1.0, 2.0)
	r := 1.0
	c := complex(r, 2)
	var x, y, z any = a, b, c
	fmt.Println(x == y, y == z, x == z, x == any(1+2i), z == any(1+2i))
	var p, q, s any = complex64(1 + 2i), complex64(c), complex(float32(r), 2)
	fmt.Println(p == q, q == s, p == s, p == x, q == z)
	var t complex64 = 1 + 2i
	u := t * 1
	fmt.Println(any(t) == p, any(u) == p, any(u) == q, any(t) == q)
	fmt.Printf("%T %T %T\n", u, q, s)
	m := map[any]int{p: 1}
	fmt.Println(m[q], m[s], m[any(t)], map[any]int{x: 1}[z])
}
