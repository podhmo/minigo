// A [][]byte that a host function returns keeps its type.
package main

import (
	"bytes"
	"fmt"
	"regexp"
)

type R struct{ L [][]byte }

func f(x [][]byte) int { return len(x) }
func main() {
	a := bytes.Split([]byte("a,b"), []byte(","))
	fmt.Printf("%T %q %d\n", a, a, f(a))
	var i any = a
	_, ok := i.([][]byte)
	fmt.Println(ok)
	r := R{a}
	fmt.Printf("%T %s\n", r.L, r.L)
	a = append(a, []byte("c"))
	fmt.Printf("%T %q\n", a, a)
	b := bytes.Fields([]byte("x y"))
	fmt.Printf("%T %q\n", b, b)
	c := regexp.MustCompile("(a)(b)").FindSubmatch([]byte("ab"))
	fmt.Printf("%T %q\n", c, c)
	i = c
	_, ok = i.([][]byte)
	fmt.Println(ok)
	d := regexp.MustCompile("(a)(b)").FindAllSubmatch([]byte("abab"), -1)
	fmt.Printf("%T %q %T\n", d, d, d[0])
	i = d
	_, ok = i.([][][]byte)
	fmt.Println(ok)
}
