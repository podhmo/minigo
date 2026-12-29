package main

import "fmt"

type P[K comparable, V any] struct {
	k K
	v V
}

type S[T any] struct{ xs []T }

func (s S[T]) all() ([]T, error)                   { return s.xs, nil }
func (s S[T]) both() (map[string]T, S[T])          { return map[string]T{"a": s.xs[0]}, s }
func Map[R any](n int, f func(int) R) ([]R, error) { return make([]R, n), nil }
func Split[K comparable, V any](m map[K]V) (ks []K, vs []V, ps map[K]P[K, V]) {
	ps = map[K]P[K, V]{}
	for k, v := range m {
		ks, vs, ps[k] = append(ks, k), append(vs, v), P[K, V]{k, v}
	}
	return
}
func Ch[T any](v T) (chan T, func() T, *T) {
	c := make(chan T, 1)
	c <- v
	return c, func() T { return v }, &v
}

type N []string

func main() {
	r, err := Map(2, func(x int) string { return "" })
	fmt.Printf("%q %v %T\n", r, err, r)
	r = append(r, "x")
	fmt.Printf("%q %T\n", r, r)
	r2, err := Map[int](1, func(x int) int { return x })
	r2 = append(r2, 3)
	fmt.Println(r2, err)
	ks, vs, ps := Split(map[string]int{"a": 1})
	ks = []string{"b"}
	fmt.Printf("%v %v %v %T %T\n", ks, vs, ps, ks, ps)
	c, f, p := Ch(1.5)
	fmt.Printf("%v %v %v %T %T %T\n", <-c, f(), *p, c, f, p)
	f = func() float64 { return 2 }
	fmt.Println(f())
	s := S[int]{[]int{1}}
	xs, err := s.all()
	xs, _ = s.all()
	m, s2 := s.both()
	m, s2 = s2.both()
	fmt.Printf("%v %T %v %T %v\n", xs, xs, m, m, s2)
	if q, err := Map(1, func(int) []string { return nil }); err == nil {
		q = [][]string{N{"z"}}
		fmt.Printf("%v %T\n", q, q[0])
	}
}
