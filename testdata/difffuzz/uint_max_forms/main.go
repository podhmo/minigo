// The largest uint is equal to itself however it was made.
package main

import (
	"fmt"
	"reflect"
	"strconv"
)

func conv[T uint | uint64](s string) []T {
	u, _ := strconv.ParseUint(s, 10, 64)
	return append([]T(nil), T(u))
}

func main() {
	m := ^uint(0)
	a := []uint{m}
	b := conv[uint]("18446744073709551615")
	fmt.Println(a[0] == b[0], reflect.DeepEqual(a, b), reflect.ValueOf(b).Index(0).Uint(), reflect.ValueOf(a).Index(0).Uint())
	c := conv[uint64]("18446744073709551615")
	d := []uint64{1<<64 - 1}
	fmt.Println(c[0] == d[0], reflect.DeepEqual(c, d), reflect.ValueOf(c).Index(0).Uint(), reflect.ValueOf(d).Index(0).Uint())
	fmt.Println(any(a[0]) == any(b[0]), map[uint]int{m: 1}[b[0]], reflect.DeepEqual(a[0], b[0]))
	fmt.Println(b[0]>>1, b[0]/3, b[0] > 5, float64(b[0]), reflect.ValueOf(b[0]).Uint())
}
