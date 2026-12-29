package main

import (
	"encoding"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"text/template"
)

type A int

func (A) String(x int) string { return "bad" }

type B int

func (B) Error() int { return 1 }

type C int

func (C) MarshalJSON() string { return "bad" }

type D int

func (D) Format(a, b int) {}

type E int

func (E) GoString() int { return 1 }

type F struct{ X int }

func (*F) UnmarshalJSON(s string) error { return errors.New("bad") }

type G struct{ X int }

func (G) MarshalText() string { return "bad" }

type H struct{ error }

func (H) Unwrap() string { return "" }
func (H) Is(x int) bool  { return true }
func (H) As(x int) bool  { return true }

type I struct{}

func (I) Write(s string) (int, error) { return 0, nil }

type K struct{ X int }

func (*K) Scan(v any) error { return nil }

type V struct{ json.SyntaxError }

func main() {
	fmt.Println(A(1), B(2), D(3))
	fmt.Printf("%#v %v\n", E(4), E(4))
	b, err := json.Marshal([]any{C(5), G{6}, map[G]int{}})
	_ = b
	fmt.Println(err != nil)
	b, err = json.Marshal([]any{C(5), G{6}})
	fmt.Println(string(b), err)
	var f F
	fmt.Println(json.Unmarshal([]byte(`{"X":7}`), &f), f)
	h := H{errors.New("x")}
	fmt.Println(errors.Is(h, io.EOF), errors.Unwrap(h))
	_, ok := any(G{}).(encoding.TextMarshaler)
	_, ok2 := any(I{}).(io.Writer)
	fmt.Println(ok, ok2)
	var v V
	fmt.Println(&v.Offset == &v.SyntaxError.Offset)
	m := map[any]int{&v.Offset: 1}
	fmt.Println(m[&v.SyntaxError.Offset])
	template.Must(template.New("").Parse("{{.}}\n")).Execute(os.Stdout, A(8))
	fs := flag.NewFlagSet("", flag.ContinueOnError)
	fs.Int64Var(&v.Offset, "o", 5, "")
	fs.Parse([]string{"-o", "9"})
	fmt.Println(v.Offset)
	fmt.Sscan("12", &v.Offset)
	fmt.Println(v.Offset)
}
