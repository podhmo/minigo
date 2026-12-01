package main

import "fmt"

func mapValues[T any, R any](xs []T, f func(T) R) []R {
	out := make([]R, 0, len(xs))
	for _, x := range xs {
		out = append(out, f(x))
	}
	return out
}
func main() {
	xs := mapValues([]int{1, 2, 3}, func(x int) string { return fmt.Sprint(x * 2) })
	fmt.Println(xs)
}
