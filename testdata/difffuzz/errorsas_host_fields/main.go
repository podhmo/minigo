// A field of a host struct is a valid errors.As target when its type can
// hold an error.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"strconv"
)

type E struct{ N int }

func (E) Error() string { return "e" }

type W struct {
	*strconv.NumError
	U url.Error
}

func try(name string, f func() bool) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println(name, "panic", r)
		}
	}()
	fmt.Println(name, f())
}

func main() {
	err := errors.New("x")
	n := &strconv.NumError{}
	try("NumError.Err", func() bool { return errors.As(err, &n.Err) })
	fmt.Println(n.Err)
	var v strconv.NumError
	try("value.Err", func() bool { return errors.As(E{1}, &v.Err) })
	fmt.Println(v.Err)
	try("NumError.Num", func() bool { return errors.As(err, &n.Num) })
	p := &fs.PathError{Op: "o"}
	try("PathError.Err", func() bool { return errors.As(err, &p.Err) })
	try("PathError.Op", func() bool { return errors.As(err, &p.Op) })
	fmt.Println(p)
	w := W{NumError: &strconv.NumError{}}
	try("W.Err", func() bool { return errors.As(err, &w.Err) })
	try("W.U.Err", func() bool { return errors.As(err, &w.U.Err) })
	try("W.NumError", func() bool { return errors.As(n, &w.NumError) })
	fmt.Println(w.Err, w.U.Err)
	u := &json.UnmarshalTypeError{}
	try("Offset", func() bool { return errors.As(err, &u.Offset) })
	es := []error{nil}
	try("elem", func() bool { return errors.As(err, &es[0]) })
	fmt.Println(es)
	ps := []*fs.PathError{p}
	try("elem.Err", func() bool { return errors.As(E{2}, &ps[0].Err) })
	fmt.Println(p.Err)
	var np *strconv.NumError
	try("nil base", func() bool { return errors.As(err, &np.Err) })
}
