package main

import "fmt"

type Setter[B any] interface {
	Set(string)
	*B
}
type SI int

func (p *SI) Set(s string) { *p = SI(len(s)) }
func from[T any, PT Setter[T]](s []string) []T {
	r := make([]T, len(s))
	for i, v := range s {
		PT(&r[i]).Set(v)
	}
	return r
}
func main() {
	fmt.Println(from[SI]([]string{"a", "bb"}))
	fmt.Println(from[SI, *SI]([]string{"a", "bb"}))
}
