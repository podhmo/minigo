// An argument of a variadic parameter gets the named element type.
package main

import (
	"fmt"
	"net/http"
)

type MW interface {
	Middleware(h http.Handler) http.Handler
}
type F func(http.Handler) http.Handler

func (f F) Middleware(h http.Handler) http.Handler { return f(h) }

type R struct{ ms []MW }

func (r *R) Use(fs ...F) {
	for _, f := range fs {
		r.ms = append(r.ms, f)
	}
}

type T struct{}

func (T) M(h http.Handler) http.Handler { return h }
func main() {
	r := &R{}
	r.Use(func(h http.Handler) http.Handler { return h })
	r.Use(T{}.M)
	for _, m := range r.ms {
		fmt.Println(m.Middleware(nil) == nil)
	}
	r.ms = append(r.ms, F(T{}.M))
	fmt.Printf("%T\n", r.ms[0])
}
