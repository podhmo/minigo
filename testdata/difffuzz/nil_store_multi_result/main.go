// The same for the first result of a call with several results.
package main

import "fmt"

type rc struct{ n int }

func (r *rc) Close() error { return nil }

type closer interface{ Close() error }

func d1(f func() (closer, error)) {
	conn, _ := f()
	conn = nil
	fmt.Println(conn == nil, conn != nil)
}
func d2(f func() (closer, error)) {
	conn, _ := f()
	func() { fmt.Println(conn == nil) }()
	conn = nil
	fmt.Println(conn == nil, conn != nil)
}
func d3(f func() closer) {
	conn := f()
	defer func() { fmt.Println(conn == nil) }()
	conn = nil
}
func f4() (closer, error) { return &rc{}, nil }
func d4() {
	conn, _ := f4()
	defer func() { fmt.Println(conn == nil) }()
	conn = nil
}
func d5(f func() (closer, error)) {
	var conn closer
	conn, _ = f()
	defer func() { fmt.Println(conn == nil) }()
	conn = nil
}
func d6(m map[string]closer) {
	conn := m["a"]
	conn2, _ := m["a"]
	conn = nil
	conn2 = nil
	fmt.Println(conn == nil, conn2 == nil)
	s := []closer{&rc{}}
	x := s[0]
	x = nil
	fmt.Println(x == nil)
	for _, y := range s {
		y = nil
		fmt.Println(y == nil)
	}
	ch := make(chan closer, 1)
	ch <- &rc{}
	z, _ := <-ch
	z = nil
	fmt.Println(z == nil)
	fs := map[string]func() closer{"a": func() closer { return &rc{} }}
	w := fs["a"]()
	w = nil
	fmt.Println(w == nil)
	g := fs["a"]
	v := g()
	v = nil
	fmt.Println(v == nil)
}

func main() {
	f := func() (closer, error) { return &rc{}, nil }
	d1(f)
	d2(f)
	d3(func() closer { return &rc{} })
	d4()
	d5(f)
	d6(map[string]closer{"a": &rc{}})
}
