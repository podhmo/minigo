// errors.As and errors.AsType skip a cause whose method has the right
// name but another signature, and write through converted pointers.
package main

import (
	"errors"
	"fmt"
	"io/fs"
	"strconv"
)

type Base interface {
	error
	Code() int
}
type Target Base

type S struct{}

func (S) Error() string { return "S" }
func (S) Code() string  { return "s" }

type I struct{}

func (*I) Error() string { return "I" }
func (*I) Code() int     { return 7 }

type A struct{ N int }
type B struct{ N int }

func (b B) Error() string { return fmt.Sprint("B", b.N) }

type PB *B

type HasCode interface{ Code() int }

func main() {
	j := errors.Join(S{}, &I{}, B{7})
	var u struct {
		T Target
		B Base
		A A
		H HasCode
		N interface{ Code() string }
	}
	fmt.Println(errors.As(j, &u.T), u.T, errors.As(j, &u.B), u.B, errors.As(j, &u.H), u.H, errors.As(j, &u.N), u.N)
	b, ok := errors.AsType[Target](j)
	fmt.Println(b, ok)
	_, ok = errors.AsType[Base](S{})
	fmt.Println(ok)
	var a A
	fmt.Println(errors.As(j, (*B)(&a)), a.N)
	fmt.Println(errors.As(B{8}, (*B)(&u.A)), u.A)
	var b2 B
	var pb PB = &b2
	fmt.Println(errors.As(j, pb), b2)
	fmt.Printf("%T %T\n", a, u.A)
	l := []A{{}}
	fmt.Println(errors.As(j, (*B)(&l[0])), l)
	_, nerr := strconv.Atoi("zz")
	var h struct {
		P *fs.PathError
		N *strconv.NumError
		V fs.PathError
	}
	fmt.Println(errors.As(nerr, &h.P), errors.As(nerr, &h.N), h.N.Num)
	var np *I
	var w error = np
	var ip *I = &I{}
	fmt.Println(errors.As(w, &ip), ip == nil)
}
