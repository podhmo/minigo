// Generic inference takes the static type of an argument: an interface when
// the argument is a call, a field or an element of interface type, whatever
// value it holds.
package main

import "fmt"

type BP interface{ Trigger() string }
type a struct{}

func (*a) Trigger() string { return "a" }
func (*a) Mk() BP          { return &a{} }
func NewA() BP             { return &a{} }
func NewO(o ...int) BP     { return &a{} }
func NewP() *a             { return &a{} }
func NewE() error          { return fmt.Errorf("x") }

func NewM() (BP, error) { return &a{}, nil }

var G = NewA()

type H struct{ F BP }

func Name[T any](v T) string { return fmt.Sprintf("%T", new(T)) }

func main() {
	fmt.Println(Name(NewA()), "call")
	fmt.Println(Name(NewO(1)), "callargs")
	fmt.Println(Name(NewE()), "err")
	fmt.Println(Name(NewP()), "ptr")
	x := NewA()
	fmt.Println(Name(x), "define")
	var y BP = &a{}
	fmt.Println(Name(y), "var")
	h := H{&a{}}
	fmt.Println(Name(h.F), "field")
	s := []BP{&a{}}
	fmt.Println(Name(s[0]), "index")
	fmt.Println(Name((&a{}).Mk()), "method")
	m, err := NewM()
	fmt.Println(Name(m), Name(err), "multi")
	fmt.Println(Name(G), "global")
	g := G
	fmt.Println(Name(g), "globalcopy")
	f := h.F
	fmt.Println(Name(f), f == h.F, f == x, "fielddefine")
	fmt.Printf("%T %T addr\n", &x, &f)
	ph := &h
	fmt.Println(Name(ph.F), "ptrfield")
	mm := map[string]BP{"k": &a{}}
	e, ok := mm["k"]
	fmt.Println(Name(mm["k"]), Name(e), ok, "map")
	pb := &y
	fmt.Println(Name(*pb), "deref")
	mk := (&a{}).Mk()
	fmt.Println(Name(mk), "methoddefine")
	x = nil
	fmt.Println(Name(x), x == nil, "nil")
	func() {
		type BP int
		fmt.Println(Name(NewA()), Name(BP(1)), Name(m), "shadow")
	}()
	for _, e := range s {
		fmt.Println(Name(e), "range")
	}
	fmt.Println(Name(BP(&a{})), "conv")
}
