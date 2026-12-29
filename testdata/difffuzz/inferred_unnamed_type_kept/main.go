package main

import "fmt"

// A variable whose type the compiler cannot spell (the result of a generic
// call or of a function literal, an element of such a value) keeps its
// unnamed type when a named value is stored in it.

type (
	Names  []string
	Counts map[string]int
	Get    func() int
	W      struct{ n int }
	Ws     []W
)

func Map[R any](f func() R) []R                 { return []R{f()} }
func Pair[R any](f func() R) ([]R, error)       { return []R{f()}, nil }
func One[K comparable, V any](k K, v V) map[K]V { return map[K]V{k: v} }
func Const[T any](v T) func() T                 { return func() T { return v } }
func Nothing[T any](T) []T                      { return nil }

var global = Map(func() string { return "g" })

func inside[T any](x T, named []T) {
	wrap := func(v T) []T { return []T{v} }
	y := wrap(x)
	y = append(y, x)
	fmt.Printf("%T %v\n", y, y)
	z, err := Pair(func() T { return x })
	z = named
	fmt.Printf("%T %v %v\n", z, z, err)
}

func main() {
	r := Map(func() string { return "" })
	r = Names{"a"}
	fmt.Printf("%T %v\n", r, r)
	_, ok := any(r).([]string)
	fmt.Println(ok)

	b := func() []W { return nil }()
	b = Ws{{1}}
	fmt.Printf("%T %v\n", b, b)

	m := One("a", 1)
	m = Counts{"b": 2}
	fmt.Printf("%T %v\n", m, m)

	f := Const(1)
	f = Get(func() int { return 2 })
	fmt.Printf("%T %v\n", f, f())

	n := Nothing("")
	n = Names{"z"}
	fmt.Printf("%T %v\n", n, n)

	global = Names{"h"}
	fmt.Printf("%T %v\n", global, global)

	nested := One("k", []string{"v"})
	e := nested["k"]
	e = Names{"w"}
	fmt.Printf("%T %v\n", e, e)
	for _, v := range nested {
		v = Names{"x"}
		fmt.Printf("%T %v\n", v, v)
	}

	named := Map(func() Names { return nil })
	named[0] = []string{"k"}
	fmt.Printf("%T %T\n", named, named[0])

	inside("s", Names{"t"})
	inside(W{1}, Ws{{2}})
}
