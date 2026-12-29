package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"reflect"
	"strings"
)

func neg(v any) any {
	switch v := v.(type) {
	case json.Number:
		if strings.HasPrefix(string(v), "-") {
			return v[1:]
		}
		return "-" + v
	}
	return nil
}

type S string

func cut[T ~string](t T) T { return t[1:] }
func (s S) M()             {}

func main() {
	var v any = json.Number("12")
	a := neg(v)
	fmt.Printf("%T %v\n", a, a)
	b := neg(a)
	fmt.Printf("%T %v\n", b, b)
	s := S("abc")
	var x any = s[1:]
	fmt.Printf("%T\n", x)
	x = s[:]
	fmt.Printf("%T\n", x)
	x = s + "d"
	fmt.Printf("%T\n", x)
	n := json.Number("345")
	t := n[1:]
	fmt.Printf("%T %T\n", t, n[:2])
	h := template.HTML("<b>")
	fmt.Printf("%T %T\n", h[1:], h[:1]+h[2:])
	var st reflect.StructTag = "ab"
	fmt.Printf("%T\n", st[1:])
	u := template.HTML("x" + os.Args[0])
	fmt.Printf("%T\n", u[:1])
	fmt.Printf("%T %v\n", cut(s), cut("xyz"))
	i, err := n[1:].Int64()
	fmt.Println(i, err)
}
