package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"reflect"
	"strconv"
)

type MyI int64

func set(p *int64)                   { *p++ }
func gen[T any](p *T) T              { return *p }
func num(s string) *strconv.NumError { return &strconv.NumError{Num: s} }

func main() {
	e := json.SyntaxError{}
	p := &e.Offset
	set(p)
	set(&e.Offset)
	fmt.Println(e.Offset, *p, gen(p), p == &e.Offset)
	q := (*MyI)(p)
	*q = 8
	fmt.Println(e.Offset, *q)
	fs := flag.NewFlagSet("", flag.ContinueOnError)
	fs.Int64Var(&e.Offset, "o", 5, "")
	u := &url.URL{}
	fs.StringVar(&u.Host, "h", "x", "")
	fs.BoolVar(&u.ForceQuery, "f", false, "")
	fmt.Println(fs.Parse([]string{"-o", "9", "-f"}), e.Offset, u.Host, u.ForceQuery)
	fmt.Println(json.Unmarshal([]byte("77"), &e.Offset), e.Offset)
	reflect.ValueOf(&u.Host).Elem().SetString("z")
	fmt.Println(u.Host, *p)
	m := map[*int64]string{p: "a"}
	fmt.Println(m[&e.Offset])
	n := num("1")
	s := &n.Num
	n = num("2")
	*s = "3"
	fmt.Println(n.Num, *s)
	f := e
	r := &f.Offset
	*r = 1
	fmt.Println(e.Offset, f.Offset)
	e = json.SyntaxError{Offset: 100}
	fmt.Println(*p, e.Offset)
	*p = 101
	fmt.Println(*p, e.Offset)
	usr := &u.User
	*usr = url.User("bob")
	fmt.Printf("%v %T\n", u.User, usr)
	switch x := any(p).(type) {
	case *int64:
		*x += 1
	}
	*p += 2
	(*p)++
	fmt.Println(e.Offset)
}
