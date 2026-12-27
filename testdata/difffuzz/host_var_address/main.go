// &pkg.Var of a host package, passed to a function that swaps the value.
package main

import (
	"fmt"
	"net/http"
	"os"
)

func swap[T any](p *T, v T) func() {
	old := *p
	*p = v
	return func() { *p = old }
}
func set(p **os.File, f *os.File) { *p = f }

type S struct {
	F *os.File
	C *http.Client
	E error
}

func main() {
	s := &S{}
	swap(&s.F, os.Stdout)
	fmt.Println(s.F == os.Stdout)
	swap(&s.C, http.DefaultClient)
	swap(&http.DefaultClient, &http.Client{})
	swap(&s.E, error(os.ErrExist))
	fmt.Println(s.C == http.DefaultClient, s.E)
	o := os.Stderr
	set(&os.Stderr, os.Stdout)
	fmt.Fprintln(os.Stderr, "x")
	swap(&os.Stderr, o)
	fmt.Println(os.Stderr == o)
	defer swap(&os.Args, []string{"a"})()
	fmt.Println(os.Args)
}
