// A slice of an array sees a later assignment to the whole array.
package main

import "fmt"

type S struct{ A [2]int }

func main() {
	a := [2]int{1, 2}
	s := a[:]
	a = [2]int{8, 9}
	fmt.Println(s)
	x := S{}
	t := x.A[:]
	x.A = [2]int{3, 4}
	fmt.Println(t)
	x = S{A: [2]int{5, 6}}
	fmt.Println(t)
	var z [2][2]int
	q := z[1][:]
	z[1] = [2]int{1, 1}
	fmt.Println(q)
	z = [2][2]int{{1, 2}, {3, 4}}
	fmt.Println(q)
	p := &a
	*p = [2]int{0, 1}
	fmt.Println(s)
}
