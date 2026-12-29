package main

import "fmt"

type Inner struct{ a int }
type Tag Inner

func main() {
	e := Inner{1}
	t := Tag(e)
	fmt.Printf("%T\n", t)
	var a any = t
	fmt.Printf("%T\n", a)
	m := map[Tag]int{t: 1}
	for k := range m {
		fmt.Printf("%T\n", k)
	}
	m2 := map[Tag]int{}
	m2[t] = 1
	for k := range m2 {
		fmt.Printf("%T\n", k)
	}
	m3 := map[any]int{t: 1}
	for k := range m3 {
		fmt.Printf("%T\n", k)
	}
	s := []Tag{t}
	fmt.Printf("%T\n", s[0])
	mv := map[int]Tag{1: t}
	fmt.Printf("%T\n", mv[1])
	for _, v := range mv {
		fmt.Printf("%T\n", v)
	}
	q := struct{ T Tag }{t}
	fmt.Printf("%T\n", q.T)
	c := make(chan Tag, 1)
	c <- t
	fmt.Printf("%T\n", <-c)
	ar := map[[1]Tag]int{{t}: 1}
	for k := range ar {
		fmt.Printf("%T %T\n", k, k[0])
	}
}
